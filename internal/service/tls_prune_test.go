package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// storedTLSPair uploads a fresh key and certificate through StoreTLSFile and
// returns the https block that references them.
func storedTLSPair(t *testing.T, svc *ConfigService) *model.HttpsConfig {
	t.Helper()
	pair := newTLSTestPair(t)
	keyPath, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	certPath, err := svc.StoreTLSFile("cert", pair.certPEM)
	if err != nil {
		t.Fatal(err)
	}
	return &model.HttpsConfig{Key: keyPath, Cert: certPath}
}

func httpsConfig(https *model.HttpsConfig) model.NodeRedConfig {
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = https
	return cfg
}

func TestSave_PrunesTheTLSFilesTheConfigurationSwitchedAwayFrom(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	oldHTTPS := storedTLSPair(t, svc)
	if err := svc.Save(httpsConfig(oldHTTPS)); err != nil {
		t.Fatal(err)
	}
	newHTTPS := storedTLSPair(t, svc)
	if err := svc.Save(httpsConfig(newHTTPS)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{oldHTTPS.Key, oldHTTPS.Cert} {
		if tlsFileExists(t, p) {
			t.Errorf("a replaced file must be removed after the switch: %s", p)
		}
	}
	for _, p := range []string{newHTTPS.Key, newHTTPS.Cert} {
		if !tlsFileExists(t, p) {
			t.Errorf("a referenced file must stay: %s", p)
		}
	}
}

func TestSave_KeepsAStagedUploadAcrossAnUnrelatedSave(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	active := storedTLSPair(t, svc)
	if err := svc.Save(httpsConfig(active)); err != nil {
		t.Fatal(err)
	}
	staged := storedTLSPair(t, svc)
	cfg := httpsConfig(active)
	cfg.UIPort, cfg.Port = 1881, 1881
	if err := svc.Save(cfg); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{staged.Key, staged.Cert, active.Key, active.Cert} {
		if !tlsFileExists(t, p) {
			t.Errorf("an unrelated save must not remove %s", p)
		}
	}
}

func TestSave_RejectedSaveRemovesNoTLSFile(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	active := storedTLSPair(t, svc)
	if err := svc.Save(httpsConfig(active)); err != nil {
		t.Fatal(err)
	}
	other := storedTLSPair(t, svc)
	// A key paired with another upload's certificate is rejected.
	mismatched := &model.HttpsConfig{Key: other.Key, Cert: active.Cert}
	if err := svc.Save(httpsConfig(mismatched)); err == nil {
		t.Fatal("a mismatched key and certificate must be rejected")
	}
	for _, p := range []string{active.Key, active.Cert, other.Key, other.Cert} {
		if !tlsFileExists(t, p) {
			t.Errorf("a rejected save must not remove %s", p)
		}
	}
}

func TestStructuredApply_PrunesTheTLSFilesTheConfigurationSwitchedAwayFrom(t *testing.T) {
	for _, runtime := range []bool{false, true} {
		name := "plain coordinator"
		if runtime {
			name = "runtime coordinator"
		}
		t.Run(name, func(t *testing.T) {
			f := newApplyCoordinatorFixture(t)
			coordinator := f.coordinator
			if runtime {
				coordinator = NewRuntimeApplyCoordinator(f.apply, func(ApplyRequest) (ApplyAdapter, error) { return &fakeAdapter{name: "runtime"}, nil })
			}
			oldHTTPS := storedTLSPair(t, f.svc)
			if err := f.svc.Save(httpsConfig(oldHTTPS)); err != nil {
				t.Fatal(err)
			}
			newHTTPS := storedTLSPair(t, f.svc)
			candidate := httpsConfig(newHTTPS)
			_, err := coordinator.Apply(context.Background(), ApplyRequest{Path: f.settingsPath, Expected: f.liveRevision(t), BackupDir: filepath.Join(f.dir, "backups"), StructuredConfig: &candidate})
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{oldHTTPS.Key, oldHTTPS.Cert} {
				if tlsFileExists(t, p) {
					t.Errorf("a replaced file must be removed after a successful apply: %s", p)
				}
			}
			for _, p := range []string{newHTTPS.Key, newHTTPS.Cert} {
				if !tlsFileExists(t, p) {
					t.Errorf("a referenced file must stay: %s", p)
				}
			}
		})
	}
}

func TestStructuredApply_RolledBackApplyRemovesNoTLSFile(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	adapter := &fakeAdapter{name: "runtime", readyErr: ErrReadinessNotReady}
	coordinator := NewRuntimeApplyCoordinator(f.apply, func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil })
	oldHTTPS := storedTLSPair(t, f.svc)
	if err := f.svc.Save(httpsConfig(oldHTTPS)); err != nil {
		t.Fatal(err)
	}
	newHTTPS := storedTLSPair(t, f.svc)
	candidate := httpsConfig(newHTTPS)
	if _, err := coordinator.Apply(context.Background(), ApplyRequest{Path: f.settingsPath, Expected: f.liveRevision(t), BackupDir: filepath.Join(f.dir, "backups"), StructuredConfig: &candidate}); err == nil {
		t.Fatal("the readiness failure must fail the apply")
	}
	for _, p := range []string{oldHTTPS.Key, oldHTTPS.Cert, newHTTPS.Key, newHTTPS.Cert} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a rolled back apply must not remove %s: %v", p, err)
		}
	}
}
