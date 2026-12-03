package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/hashicorp/yamux"
	"waldo/internal/audit"
	"waldo/internal/paseo"
	"waldo/internal/profile"
	"waldo/internal/proto"
	"waldo/internal/util"
)

const paseoInitializeLine = `{"type":"control_request","request_id":"init-1","request":{"subtype":"initialize","systemPrompt":"sdk-prompt","mcpServers":{"paseo":{"type":"http","url":"http://127.0.0.1:6767/mcp/agents?callerAgentId=owned-agent","headers":{"Authorization":"Bearer local-only"}},"another":{"type":"stdio","command":"another"}}}}` + "\n"

func TestPaseoInitializePreservesSDKInput(t *testing.T) {
	o := Options{Profile: profile.Profile{Telemetry: "claude"}, Args: []string{"--await-initialize"}}
	endpoint, err := o.preparePaseo(strings.NewReader(paseoInitializeLine + startupUser))
	if err != nil {
		t.Fatal(err)
	}
	if !o.paseoInInitialize || endpoint.URL.Query().Get("callerAgentId") != "owned-agent" || endpoint.Headers.Get("Authorization") != "Bearer local-only" {
		t.Fatal("Paseo identity or credential was lost")
	}
	line := o.claudeInitialize.WithGateway("http://127.0.0.1:12345", "bridge-only")
	if bytes.Contains(line, []byte("local-only")) || bytes.Contains(line, []byte("callerAgentId")) {
		t.Fatal("original credentials or identity reached Claude input")
	}
	var msg struct {
		RequestID string `json:"request_id"`
		Request   struct {
			SystemPrompt string
			MCPServers   map[string]struct {
				URL, Command string
				Headers      map[string]string
			}
		}
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		t.Fatal(err)
	}
	server := msg.Request.MCPServers["paseo"]
	if msg.RequestID != "init-1" || msg.Request.SystemPrompt != "sdk-prompt" ||
		msg.Request.MCPServers["another"].Command != "another" ||
		server.URL != "http://127.0.0.1:12345/mcp/agents" || server.Headers["Authorization"] != "Bearer bridge-only" {
		t.Fatal("initialize request did not preserve the SDK options and bridge")
	}
	remaining, err := io.ReadAll(o.stdin)
	if err != nil || string(remaining) != startupUser {
		t.Fatal("SDK input after initialize was lost")
	}
}

func TestPaseoInitializeRejectsInvalidCredentialsOrDuplicate(t *testing.T) {
	var msg struct {
		Request json.RawMessage
	}
	if err := json.Unmarshal([]byte(paseoInitializeLine), &msg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		line  string
		error string
	}{
		{"missing bearer", nil, strings.Replace(paseoInitializeLine, "Bearer local-only", "", 1), "缺少 Bearer 认证"},
		{"duplicate", []string{"--mcp-config", string(msg.Request)}, paseoInitializeLine, "配置重复"},
		{"missing entry", nil, startupInit, paseo.ErrMissingConfig.Error()},
		{"no initialize", nil, startupUser, "必须以 initialize 请求开始"},
		{"too large", nil, strings.Repeat(" ", startupBufferLimit) + paseoInitializeLine, "超过 8 MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := Options{Profile: profile.Profile{Telemetry: "claude"}, Args: append([]string{"--await-initialize"}, tc.args...)}
			if _, err := o.preparePaseo(strings.NewReader(tc.line)); err == nil || !strings.Contains(err.Error(), tc.error) {
				t.Fatalf("expected %q, got %v", tc.error, err)
			}
		})
	}
}

func TestPaseoRequiresInitializeFlagBeforeArgumentSeparator(t *testing.T) {
	o := Options{Profile: profile.Profile{Telemetry: "claude"}, Args: []string{"--", "--await-initialize"}}
	if _, err := o.preparePaseo(strings.NewReader(paseoInitializeLine)); !errors.Is(err, paseo.ErrMissingConfig) {
		t.Fatalf("expected missing config error, got %v", err)
	}
}

func TestPaseoUsesExistingMultiplexedLink(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-only" || r.URL.RawQuery != "callerAgentId=owned-agent" {
			t.Error("caller identity changed")
		}
		io.WriteString(w, `{"tools":[]}`)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL + paseo.Path + "?callerAgentId=owned-agent")
	broker := paseo.NewBroker(&paseo.Endpoint{URL: u, Headers: http.Header{"Authorization": []string{"Bearer local-only"}}})
	defer broker.Close()
	log, err := audit.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	a, b := net.Pipe()
	client, err := yamux.Client(a, util.YamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	remote, err := yamux.Server(b, util.YamuxConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	go acceptFromB(client, &Sandbox{}, log, broker)
	gateway, err := paseo.StartGateway(func() (io.ReadWriteCloser, error) {
		st, err := remote.OpenStream()
		if err != nil {
			return nil, err
		}
		if err := proto.WriteMsg(st, proto.Header{Kind: proto.KindPaseo}); err != nil {
			st.Close()
			return nil, err
		}
		return st, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	r, _ := http.NewRequest("POST", gateway.URL+paseo.Path, strings.NewReader(`{"method":"tools/list"}`))
	r.Header.Set("Authorization", "Bearer "+gateway.Token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(data) != `{"tools":[]}` {
		t.Fatalf("%d %s", resp.StatusCode, data)
	}
}
