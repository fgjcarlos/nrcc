//go:build linux

package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// envMirrorSidecar remembers which global-config entries NRCC mirrored, so a
// removal still happens after an NRCC restart.
const envMirrorSidecar = "nrcc-env-mirror.json"

// maskedEnvValue is shown instead of values the caller may not read.
const maskedEnvValue = "********"

// Env layer names, highest precedence first as a flow's env.get sees them.
const (
	envSourceNodeRed   = "node-red"
	envSourceDotenv    = "dotenv"
	envSourceNRCC      = "nrcc"
	envSourceContainer = "container"
)

// EnvShadow is a lower layer that also defines an effective variable.
type EnvShadow struct {
	Source    string `json:"source"`
	Value     string `json:"value"`
	Encrypted bool   `json:"encrypted"`
}

// EffectiveEnvVar is one row of the effective variable list.
type EffectiveEnvVar struct {
	Key         string      `json:"key"`
	Value       string      `json:"value"`
	Type        string      `json:"type"`
	Description string      `json:"description"`
	Encrypted   bool        `json:"encrypted"`
	Source      string      `json:"source"`
	Managed     bool        `json:"managed"`
	Shadows     []EnvShadow `json:"shadows"`
}

// EffectiveEnv is the layered view of every variable Node-RED receives.
type EffectiveEnv struct {
	Variables []EffectiveEnvVar `json:"variables"`
	Unmanaged []string          `json:"unmanaged"`
}

func (s *EnvService) dotenvPath() string { return filepath.Join(s.configSvc.dataDir, ".env") }

func (s *EnvService) mirrorSidecarPath() string {
	return filepath.Join(s.configSvc.dataDir, envMirrorSidecar)
}

func readMirrorSidecar(path string) ([]string, error) {
	// #nosec G304,G703 -- path is the operator-configured data directory plus a constant filename.
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read env mirror sidecar: %w", err)
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("parse env mirror sidecar: %w", err)
	}
	return keys, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func isSecretEnvVar(ev model.EnvVar) bool { return ev.Encrypted || ev.Type == "secret" }

// Effective lists every variable Node-RED will receive from the NRCC-owned
// layers, with its source and the lower layers it shadows. It is read-only and
// never shells out. reveal=false (non-admin callers) masks every non-empty
// value; encrypted NRCC values are blank for everyone and container values are
// always masked.
func (s *EnvService) Effective(reveal bool) (EffectiveEnv, error) {
	config, err := s.configSvc.readStored()
	if err != nil {
		return EffectiveEnv{}, fmt.Errorf("failed to get config: %w", err)
	}
	dotenv, err := parseEnvFile(s.dotenvPath())
	if err != nil {
		return EffectiveEnv{}, err
	}
	store := make(map[string]model.EnvVar, len(config.EnvVars))
	for _, ev := range migrateEnvVars(config.EnvVars) {
		store[ev.Key] = ev
	}

	// Layer 1 is drift only: entries NRCC does not own. NRCC owns the keys it
	// mirrored before (the sidecar, pending removal) and the keys it will
	// mirror at the next reconcile (eligible store keys).
	nodeRed := map[string]string{}
	entries, err := s.nodeRedGlobalEnvList()
	if err != nil {
		// An unreadable flows.json must not turn the page into an error.
		log.Printf("env: effective list cannot read Node-RED global env: %v", err)
	}
	mirrored, err := readMirrorSidecar(s.mirrorSidecarPath())
	if err != nil {
		log.Printf("env: %v", err)
	}
	owned := make(map[string]struct{}, len(mirrored))
	for _, key := range mirrored {
		owned[key] = struct{}{}
	}
	for key, ev := range store {
		if _, shadowed := dotenv[key]; !shadowed && !isSecretEnvVar(ev) {
			owned[key] = struct{}{}
		}
	}
	for _, entry := range entries {
		if _, ok := owned[entry.Name]; ok || entry.Name == "" {
			continue
		}
		if _, dup := nodeRed[entry.Name]; !dup {
			nodeRed[entry.Name] = entry.Value
		}
	}

	visible := func(value string) string {
		if value == "" || reveal {
			return value
		}
		return maskedEnvValue
	}
	keys := map[string]struct{}{}
	for k := range nodeRed {
		keys[k] = struct{}{}
	}
	for k := range dotenv {
		keys[k] = struct{}{}
	}
	for k := range store {
		keys[k] = struct{}{}
	}

	result := EffectiveEnv{Variables: []EffectiveEnvVar{}, Unmanaged: sortedKeys(nodeRed)}
	for _, key := range sortedKeys(keys) {
		var layers []EnvShadow
		if v, ok := nodeRed[key]; ok {
			layers = append(layers, EnvShadow{Source: envSourceNodeRed, Value: visible(v)})
		}
		if v, ok := dotenv[key]; ok {
			layers = append(layers, EnvShadow{Source: envSourceDotenv, Value: visible(v)})
		}
		ev, managed := store[key]
		if managed {
			value := ""
			if !isSecretEnvVar(ev) {
				value = visible(ev.Value)
			}
			layers = append(layers, EnvShadow{Source: envSourceNRCC, Value: value, Encrypted: ev.Encrypted})
		}
		if _, ok := os.LookupEnv(key); ok {
			layers = append(layers, EnvShadow{Source: envSourceContainer, Value: maskedEnvValue})
		}

		row := EffectiveEnvVar{
			Key: key, Value: layers[0].Value, Source: layers[0].Source, Encrypted: layers[0].Encrypted,
			Type: "string", Managed: managed, Shadows: layers[1:],
		}
		if row.Shadows == nil {
			row.Shadows = []EnvShadow{}
		}
		if managed {
			row.Type, row.Description = ev.Type, ev.Description
		}
		result.Variables = append(result.Variables, row)
	}
	return result, nil
}

// ReconcileMirror makes the Node-RED global-config env mirror in flows.json
// match NRCC's store: it upserts every non-secret variable that dotenv does
// not shadow and removes entries NRCC owned but that are no longer eligible
// (deleted, became secret, or are now shadowed). Unmanaged entries are never
// touched. It writes nothing when nothing changes. Call it only while
// Node-RED is not running.
func (s *EnvService) ReconcileMirror() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	config, err := s.configSvc.readStored()
	if err != nil {
		return fmt.Errorf("read Node-RED config: %w", err)
	}
	dotenv, err := parseEnvFile(s.dotenvPath())
	if err != nil {
		return err
	}
	previous, err := readMirrorSidecar(s.mirrorSidecarPath())
	if err != nil {
		return err
	}

	desired := map[string]model.EnvVar{}
	retire := map[string]struct{}{}
	for _, key := range previous {
		retire[key] = struct{}{}
	}
	for _, ev := range migrateEnvVars(config.EnvVars) {
		if _, shadowed := dotenv[ev.Key]; shadowed || isSecretEnvVar(ev) {
			continue
		}
		desired[ev.Key] = ev
	}
	for key := range desired {
		delete(retire, key)
	}

	current, err := s.nodeRedGlobalEnvList()
	if err != nil {
		return err
	}
	present := make(map[string]nodeRedGlobalEnv, len(current))
	for _, entry := range current {
		if _, ok := present[entry.Name]; !ok {
			present[entry.Name] = entry
		}
	}
	changes := map[string]*model.EnvVar{}
	for key, ev := range desired {
		entry, ok := present[key]
		if !ok || entry.Value != ev.Value || entry.Type != nodeRedGlobalEnvType(ev.Type) {
			ev := ev
			changes[key] = &ev
		}
	}
	for key := range retire {
		if _, ok := present[key]; ok {
			changes[key] = nil
		}
	}
	if len(changes) > 0 {
		if err := s.syncNodeRedGlobalEnvValues(config, sortedKeys(changes), changes); err != nil {
			return err
		}
	}

	wanted := sortedKeys(desired)
	if equalStrings(previous, wanted) {
		return nil
	}
	data, err := json.Marshal(wanted)
	if err != nil {
		return fmt.Errorf("encode env mirror sidecar: %w", err)
	}
	if err := atomicWriteFile(s.mirrorSidecarPath(), data); err != nil {
		return fmt.Errorf("write env mirror sidecar: %w", err)
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Fingerprint hashes the decrypted NRCC store and the dotenv map. The process
// manager captures it at launch; a different value later means the running
// Node-RED has not seen the current variables. Only the hash leaves this
// function.
func (s *EnvService) Fingerprint() (string, error) {
	config, err := s.configSvc.readStored()
	if err != nil {
		return "", fmt.Errorf("read Node-RED config: %w", err)
	}
	dotenv, err := parseEnvFile(s.dotenvPath())
	if err != nil {
		return "", err
	}
	h := sha256.New()
	field := func(parts ...string) {
		for _, p := range parts {
			_, _ = fmt.Fprintf(h, "%d:%s;", len(p), p)
		}
	}
	store := migrateEnvVars(config.EnvVars)
	sort.Slice(store, func(i, j int) bool { return store[i].Key < store[j].Key })
	for _, ev := range store {
		value, err := s.decryptedValue(ev)
		if err != nil {
			return "", err
		}
		field("nrcc", ev.Key, ev.Type, value)
	}
	for _, key := range sortedKeys(dotenv) {
		field("dotenv", key, dotenv[key])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// WithDataDirLock runs fn while holding the data-dir operation lock shared by
// restore, backup and apply. A held lock returns ErrDataDirBusy, and a failed
// restore awaiting boot recovery returns ErrRestorePending.
func (s *EnvService) WithDataDirLock(fn func() error) error {
	release, err := acquireIdleDataDirLock(s.configSvc.dataDir)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}
