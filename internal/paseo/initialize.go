package paseo

import (
	"encoding/json"
	"fmt"
)

// InitializeRequest holds the Claude SDK's first stream-json request after
// removing the Paseo endpoint. All other SDK fields are preserved.
type InitializeRequest struct {
	message map[string]json.RawMessage
	request map[string]json.RawMessage
	servers map[string]json.RawMessage
}

func ParseInitialize(line []byte) (*InitializeRequest, *Endpoint, error) {
	var init InitializeRequest
	if json.Unmarshal(line, &init.message) != nil ||
		string(init.message["type"]) != `"control_request"` ||
		json.Unmarshal(init.message["request"], &init.request) != nil ||
		string(init.request["subtype"]) != `"initialize"` {
		return nil, nil, fmt.Errorf("Claude stdin 必须以 initialize 请求开始")
	}
	if raw, ok := init.request["mcpServers"]; ok {
		if json.Unmarshal(raw, &init.servers) != nil {
			return nil, nil, fmt.Errorf("Claude initialize 的 mcpServers 无效")
		}
	}
	raw, ok := init.servers["paseo"]
	if !ok {
		return &init, nil, nil
	}
	endpoint, err := parseEndpoint(raw)
	if err != nil {
		return nil, nil, err
	}
	delete(init.servers, "paseo")
	delete(init.request, "mcpServers")
	delete(init.message, "request")
	return &init, endpoint, nil
}

func (i *InitializeRequest) HasServer(name string) bool {
	_, ok := i.servers[name]
	return ok
}

// WithGateway restores the server entry using only B's temporary credential.
func (i *InitializeRequest) WithGateway(address, token string) []byte {
	i.servers["paseo"] = gatewayConfig(address, token)
	i.request["mcpServers"], _ = json.Marshal(i.servers)
	i.message["request"], _ = json.Marshal(i.request)
	data, _ := json.Marshal(i.message)
	return append(data, '\n')
}
