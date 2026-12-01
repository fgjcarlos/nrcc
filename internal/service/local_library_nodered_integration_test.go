package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalLibraryNodeREDIntegration(t *testing.T) {
	binary, err := exec.LookPath("node-red")
	if err != nil {
		t.Skipf("Node-RED integration skipped: node-red CLI is unavailable: %v", err)
	}
	helpCtx, cancelHelp := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelHelp()
	// #nosec G204 -- integration prerequisite: LookPath resolves the installed Node-RED CLI; no request input is executed.
	help := exec.CommandContext(helpCtx, binary, "--help")
	helpOutput, err := help.CombinedOutput()
	if err != nil {
		t.Fatalf("node-red --help failed: %v\n%s", err, helpOutput)
	}
	if !strings.Contains(string(helpOutput), "Node-RED v5.0.1") {
		t.Fatalf("node-red --help did not confirm Node-RED v5.0.1:\n%s", helpOutput)
	}

	root := t.TempDir()
	settingsPath := filepath.Join(root, "settings.js")
	settings := strings.Replace(validSettingsJS(t), "uiPort: 1880,", "uiPort: 1880,\n  uiHost: '127.0.0.1',", 1)
	if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
		t.Fatalf("write isolated settings.js: %v", err)
	}
	packageDir := filepath.Join(root, "package-source")
	if err := os.Mkdir(packageDir, 0o700); err != nil {
		t.Fatalf("create benign package source: %v", err)
	}
	const packageName = "nrcc-local-library-integration-fixture"
	if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"name":"`+packageName+`","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatalf("write benign package metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "index.js"), []byte("module.exports = { value: \"local-library-value\" };\n"), 0o600); err != nil {
		t.Fatalf("write benign package entry: %v", err)
	}

	config := NewIsolatedConfigService(root)
	libraries := NewLocalLibraryService(root, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	if err := libraries.RegisterWithOptions(context.Background(), "localFixture", packageDir, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatalf("register local library through service: %v", err)
	}

	port, err := localLibraryLoopbackPort()
	if err != nil {
		t.Fatalf("allocate loopback port: %v", err)
	}
	processCtx, cancelProcess := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancelProcess()
	// #nosec G204 -- integration fixture runs the verified local Node-RED binary with a temporary user directory and settings file.
	cmd := exec.CommandContext(processCtx, binary, "--userDir", root, "--settings", settingsPath, "--port", port)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root}
	var processOutput bytes.Buffer
	cmd.Stdout, cmd.Stderr = &processOutput, &processOutput
	if err := cmd.Start(); err != nil {
		t.Fatalf("start isolated Node-RED: %v", err)
	}
	processDone := make(chan error, 1)
	go func() { processDone <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			return
		}
		if err := cmd.Process.Kill(); err != nil && !strings.Contains(err.Error(), "process already finished") {
			t.Errorf("stop isolated Node-RED process: %v", err)
		}
		select {
		case err := <-processDone:
			if err != nil && processCtx.Err() == nil {
				t.Errorf("reap isolated Node-RED process: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("isolated Node-RED process did not exit after kill")
		}
	})

	baseURL := "http://127.0.0.1:" + port
	client := &http.Client{Timeout: 3 * time.Second}
	startupDeadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case err := <-processDone:
			t.Fatalf("isolated Node-RED exited before becoming ready: %v\n%s", err, processOutput.String())
		default:
		}
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/flows", nil)
		response, requestErr := client.Do(request)
		if requestErr == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(startupDeadline) {
			t.Fatalf("isolated Node-RED did not become ready: %v\n%s", requestErr, processOutput.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	flow := []map[string]any{
		map[string]any{"id": "nrcc-integration-http-in", "type": "http in", "z": "nrcc-integration-flow", "name": "probe", "url": "/nrcc-local-library-probe", "method": "get", "upload": false, "swaggerDoc": "", "x": 120, "y": 100, "wires": [][]string{{"nrcc-integration-function"}}},
		map[string]any{"id": "nrcc-integration-function", "type": "function", "z": "nrcc-integration-flow", "name": "read local libraries", "func": "msg.payload = {global: global.get('localFixture').value, module: localLibrary.value};\nreturn msg;", "outputs": 1, "timeout": 0, "noerr": 0, "initialize": "", "finalize": "", "libs": []map[string]string{{"var": "localLibrary", "module": packageName}}, "x": 340, "y": 100, "wires": [][]string{{"nrcc-integration-http-response"}}},
		map[string]any{"id": "nrcc-integration-http-response", "type": "http response", "z": "nrcc-integration-flow", "name": "", "statusCode": "", "headers": map[string]string{}, "x": 560, "y": 100, "wires": [][]string{}},
		map[string]any{"id": "nrcc-integration-flow", "type": "tab", "label": "local library integration", "disabled": false, "info": ""},
	}
	encodedFlow, err := json.Marshal(flow)
	if err != nil {
		t.Fatalf("encode benign test flow: %v", err)
	}
	deployRequest, err := http.NewRequest(http.MethodPost, baseURL+"/flows", bytes.NewReader(encodedFlow))
	if err != nil {
		t.Fatalf("create local flow deployment request: %v", err)
	}
	deployRequest.Header.Set("Content-Type", "application/json")
	deployResponse, err := client.Do(deployRequest)
	if err != nil {
		t.Fatalf("deploy benign local test flow: %v\n%s", err, processOutput.String())
	}
	deployBody, readErr := io.ReadAll(deployResponse.Body)
	_ = deployResponse.Body.Close()
	if readErr != nil || deployResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("deploy test flow: status=%d body=%q readErr=%v", deployResponse.StatusCode, deployBody, readErr)
	}

	const want = `{"global":"local-library-value","module":"local-library-value"}`
	invokeDeadline := time.Now().Add(10 * time.Second)
	for {
		response, err := client.Get(baseURL + "/nrcc-local-library-probe")
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				if readErr != nil || string(body) != want {
					t.Fatalf("local library flow result: status=%d body=%q; want body=%q (read error: %v)", response.StatusCode, body, want, readErr)
				}
				break
			}
			if response.StatusCode != http.StatusNotFound || time.Now().After(invokeDeadline) {
				t.Fatalf("local library flow result: status=%d body=%q; want status=%d body=%q (read error: %v)\nNode-RED output:\n%s", response.StatusCode, body, http.StatusOK, want, readErr, processOutput.String())
			}
		} else if time.Now().After(invokeDeadline) {
			t.Fatalf("invoke local test flow: %v\n%s", err, processOutput.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func localLibraryLoopbackPort() (string, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	// Listener cleanup is best-effort: the helper only needs the port.
	defer func() { _ = listener.Close() }()
	return fmt.Sprint(listener.Addr().(*net.TCPAddr).Port), nil
}
