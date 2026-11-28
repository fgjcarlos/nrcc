package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fgjcarlos/nrcc/internal/store"
)

// DefaultTailscaleSocket is where the shipped compose mounts the sidecar's
// tailscaled LocalAPI socket (shared nrcc_tailscale volume, issue #1080).
const DefaultTailscaleSocket = "/var/lib/tailscale/tailscaled.sock"

const (
	TailscaleExposureLocal   = "local"
	TailscaleExposureTailnet = "tailnet"

	tailscaleLocalAPIHost    = "local-tailscaled.sock"
	tailscaleLocalAPITimeout = 10 * time.Second
	tailscaleMaxAuthKeyBytes = 512
)

var (
	ErrTailscaleUnavailable           = errors.New("tailscale sidecar is not reachable")
	ErrTailscaleLocalAPI              = errors.New("tailscale sidecar rejected the request")
	ErrTailscaleAuthKeyRequired       = errors.New("a Tailscale auth key is required")
	ErrTailscaleInvalidAuthKey        = errors.New("tailscale auth key must start with tskey- and contain no whitespace")
	ErrTailscaleInvalidHostname       = errors.New("hostname must be 1-63 lowercase letters, digits, or hyphens, not starting or ending with a hyphen")
	ErrTailscaleInvalidTag            = errors.New("ACL tags must look like tag:name (letters, digits, hyphens)")
	ErrTailscaleEncryptionKeyRequired = errors.New("NRCC_ENCRYPTION_KEY is not configured; cannot store a Tailscale auth key")

	tailscaleHostnameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	tailscaleTagRe      = regexp.MustCompile(`^tag:[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)
)

type persistedTailscaleConfig struct {
	AuthKey  string   `json:"authKey,omitempty"`
	Hostname string   `json:"hostname,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

// TailscaleConnectInput is the admin request to join the tailnet. An empty
// AuthKey reuses the stored one.
type TailscaleConnectInput struct {
	AuthKey  string   `json:"authKey"`
	Hostname string   `json:"hostname"`
	Tags     []string `json:"tags"`
}

// TailscaleURLs are the tailnet addresses of the NRCC UI and Node-RED editor.
type TailscaleURLs struct {
	NRCC    string `json:"nrcc"`
	NodeRED string `json:"nodeRed"`
}

// TailscaleStatus is the safe status view. It never carries the auth key.
type TailscaleStatus struct {
	Available          bool           `json:"available"`
	Connected          bool           `json:"connected"`
	Exposure           string         `json:"exposure"`
	BackendState       string         `json:"backendState,omitempty"`
	Hostname           string         `json:"hostname,omitempty"`
	DNSName            string         `json:"dnsName,omitempty"`
	TailnetIPs         []string       `json:"tailnetIPs"`
	URLs               *TailscaleURLs `json:"urls,omitempty"`
	Health             []string       `json:"health,omitempty"`
	ConfiguredHostname string         `json:"configuredHostname,omitempty"`
	Tags               []string       `json:"tags"`
	AuthKeyConfigured  bool           `json:"authKeyConfigured"`
}

// localAPIStatus is the subset of tailscaled's ipnstate.Status NRCC reads.
type localAPIStatus struct {
	BackendState string
	HaveNodeKey  bool
	Health       []string
	Self         *struct {
		HostName     string
		DNSName      string
		TailscaleIPs []string
	}
	CurrentTailnet *struct {
		MagicDNSEnabled bool
	}
}

// TailscaleServiceOption configures a TailscaleService.
type TailscaleServiceOption func(*TailscaleService)

func WithTailscaleSocket(path string) TailscaleServiceOption {
	return func(s *TailscaleService) {
		if path != "" {
			s.socketPath = path
		}
	}
}

// WithTailscalePorts sets the in-container ports the tailnet reaches: the
// sidecar shares the NRCC network namespace and forwards to 127.0.0.1.
func WithTailscalePorts(nrccPort, nodeRedPort int) TailscaleServiceOption {
	return func(s *TailscaleService) {
		if nrccPort > 0 {
			s.nrccPort = nrccPort
		}
		if nodeRedPort > 0 {
			s.nodeRedPort = nodeRedPort
		}
	}
}

// TailscaleService drives the optional tailscaled sidecar through its
// LocalAPI unix socket and keeps the auth key encrypted at rest.
type TailscaleService struct {
	store         *store.JSONStore[persistedTailscaleConfig]
	encryptionKey string
	socketPath    string
	nrccPort      int
	nodeRedPort   int
	client        *http.Client
}

func NewTailscaleService(dataDir, encryptionKey string, opts ...TailscaleServiceOption) *TailscaleService {
	s := &TailscaleService{
		store:         store.NewJSONStore[persistedTailscaleConfig](filepath.Join(dataDir, "tailscale-config.json")),
		encryptionKey: encryptionKey,
		socketPath:    DefaultTailscaleSocket,
		nrccPort:      3001,
		nodeRedPort:   1880,
	}
	for _, opt := range opts {
		opt(s)
	}
	s.client = &http.Client{
		Timeout: tailscaleLocalAPITimeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", s.socketPath)
			},
		},
	}
	return s
}

// Status reports the sidecar state. An unreachable sidecar is not an error:
// the stack is simply local only.
func (s *TailscaleService) Status(ctx context.Context) (TailscaleStatus, error) {
	cfg, err := s.readConfig()
	if err != nil {
		return TailscaleStatus{}, err
	}
	st := TailscaleStatus{
		Exposure:           TailscaleExposureLocal,
		TailnetIPs:         []string{},
		ConfiguredHostname: cfg.Hostname,
		Tags:               append([]string{}, cfg.Tags...),
		AuthKeyConfigured:  cfg.AuthKey != "",
	}
	live, liveErr := s.localStatus(ctx)
	if liveErr != nil {
		return st, nil //nolint:nilerr // an unreachable sidecar means local only, not a failure
	}
	st.Available = true
	st.BackendState = live.BackendState
	st.Health = live.Health
	if live.Self != nil {
		st.Hostname = live.Self.HostName
		st.DNSName = strings.TrimSuffix(live.Self.DNSName, ".")
		st.TailnetIPs = append(st.TailnetIPs, live.Self.TailscaleIPs...)
	}
	if live.BackendState == "Running" {
		st.Connected = true
		st.Exposure = TailscaleExposureTailnet
		if host := urlHost(st, live); host != "" {
			st.URLs = &TailscaleURLs{
				NRCC:    "http://" + net.JoinHostPort(host, strconv.Itoa(s.nrccPort)),
				NodeRED: "http://" + net.JoinHostPort(host, strconv.Itoa(s.nodeRedPort)),
			}
		}
	}
	return st, nil
}

// urlHost prefers the MagicDNS name and falls back to the IPv4 address.
func urlHost(st TailscaleStatus, live localAPIStatus) string {
	if st.DNSName != "" && live.CurrentTailnet != nil && live.CurrentTailnet.MagicDNSEnabled {
		return st.DNSName
	}
	for _, ip := range st.TailnetIPs {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	if len(st.TailnetIPs) > 0 {
		return st.TailnetIPs[0]
	}
	return ""
}

// Connect validates the input, starts tailscaled with the auth key, and only
// then persists the encrypted key, hostname, and tags.
func (s *TailscaleService) Connect(ctx context.Context, in TailscaleConnectInput) error {
	in.AuthKey = strings.TrimSpace(in.AuthKey)
	in.Hostname = strings.TrimSpace(in.Hostname)
	if err := validateTailscaleInput(in); err != nil {
		return err
	}
	cfg, err := s.readConfig()
	if err != nil {
		return err
	}
	authKey := in.AuthKey
	storedKey := cfg.AuthKey
	if authKey == "" && storedKey != "" {
		if s.encryptionKey == "" {
			return ErrTailscaleEncryptionKeyRequired
		}
		if authKey, err = Decrypt(storedKey, s.encryptionKey); err != nil {
			return fmt.Errorf("decrypt Tailscale auth key: %w", err)
		}
	}
	if authKey == "" {
		return ErrTailscaleAuthKeyRequired
	}
	if in.AuthKey != "" {
		if s.encryptionKey == "" {
			return ErrTailscaleEncryptionKeyRequired
		}
		if storedKey, err = Encrypt(in.AuthKey, s.encryptionKey); err != nil {
			return fmt.Errorf("encrypt Tailscale auth key: %w", err)
		}
	}

	before, err := s.localStatus(ctx)
	if err != nil {
		return err
	}
	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}
	opts := map[string]any{
		"AuthKey": authKey,
		"UpdatePrefs": map[string]any{
			"WantRunning":   true,
			"Hostname":      in.Hostname,
			"AdvertiseTags": tags,
		},
	}
	if err := s.localAPI(ctx, http.MethodPost, "/localapi/v0/start", opts, nil, authKey); err != nil {
		return err
	}
	// Mirrors `tailscale up`: a node without a key must start the login,
	// which registers with the auth key passed to start.
	if !before.HaveNodeKey {
		if err := s.localAPI(ctx, http.MethodPost, "/localapi/v0/login-interactive", nil, nil, authKey); err != nil {
			return err
		}
	}
	if err := s.store.Update(func(p *persistedTailscaleConfig) error {
		*p = persistedTailscaleConfig{AuthKey: storedKey, Hostname: in.Hostname, Tags: in.Tags}
		return nil
	}); err != nil {
		return fmt.Errorf("persist Tailscale configuration: %w", err)
	}
	return nil
}

// Disconnect stops tailscaled (WantRunning=false) but keeps the node
// registered and the stored settings, so Connect resumes without a new key.
func (s *TailscaleService) Disconnect(ctx context.Context) error {
	body := map[string]any{"WantRunning": false, "WantRunningSet": true}
	return s.localAPI(ctx, http.MethodPatch, "/localapi/v0/prefs", body, nil, "")
}

// Logout removes the node from the tailnet and forgets the stored auth key.
func (s *TailscaleService) Logout(ctx context.Context) error {
	if err := s.localAPI(ctx, http.MethodPost, "/localapi/v0/logout", nil, nil, ""); err != nil {
		return err
	}
	if !s.store.Exists() {
		return nil
	}
	if err := s.store.Update(func(p *persistedTailscaleConfig) error {
		p.AuthKey = ""
		return nil
	}); err != nil {
		return fmt.Errorf("persist Tailscale configuration: %w", err)
	}
	return nil
}

func validateTailscaleInput(in TailscaleConnectInput) error {
	if in.AuthKey != "" && (!strings.HasPrefix(in.AuthKey, "tskey-") || len(in.AuthKey) > tailscaleMaxAuthKeyBytes || strings.ContainsAny(in.AuthKey, " \t\r\n")) {
		return ErrTailscaleInvalidAuthKey
	}
	if in.Hostname != "" && !tailscaleHostnameRe.MatchString(in.Hostname) {
		return ErrTailscaleInvalidHostname
	}
	for _, tag := range in.Tags {
		if !tailscaleTagRe.MatchString(tag) {
			return ErrTailscaleInvalidTag
		}
	}
	return nil
}

func (s *TailscaleService) readConfig() (persistedTailscaleConfig, error) {
	cfg, err := s.store.Read()
	if errors.Is(err, os.ErrNotExist) {
		return persistedTailscaleConfig{}, nil
	}
	if err != nil {
		return persistedTailscaleConfig{}, fmt.Errorf("read Tailscale configuration: %w", err)
	}
	return cfg, nil
}

func (s *TailscaleService) localStatus(ctx context.Context) (localAPIStatus, error) {
	var st localAPIStatus
	err := s.localAPI(ctx, http.MethodGet, "/localapi/v0/status?peers=false", nil, &st, "")
	return st, err
}

// localAPI calls tailscaled. secret is redacted from any error text so a
// sidecar error can never echo the auth key back to logs or clients.
func (s *TailscaleService) localAPI(ctx context.Context, method, path string, in, out any, secret string) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode Tailscale request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+tailscaleLocalAPIHost+path, body)
	if err != nil {
		return fmt.Errorf("build Tailscale request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return ErrTailscaleUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(raw))
		var e struct{ Error string }
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("%w: %s", ErrTailscaleLocalAPI, msg)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode Tailscale response: %w", err)
		}
	}
	return nil
}
