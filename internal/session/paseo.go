package session

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"

	"waldo/internal/paseo"
)

func (o *Options) preparePaseo(stdin io.Reader) (*paseo.Endpoint, error) {
	args, endpoint, err := paseo.Configs(o.Args)
	if err != nil && !errors.Is(err, paseo.ErrMissingConfig) {
		return nil, err
	}
	o.Args = args
	if stdin != nil && o.awaitsClaudeInitialize() {
		// The SDK sends initialize as soon as it spawns the process. Read it on
		// A so the original endpoint is never sent over the remote link.
		input := bufio.NewReader(stdin)
		line, err := readInitializeLine(input)
		if err != nil {
			return nil, err
		}
		init, fromStdin, err := paseo.ParseInitialize(line)
		if err != nil {
			return nil, err
		}
		o.claudeInitialize = init
		o.stdin = input
		if fromStdin != nil {
			if endpoint != nil {
				return nil, fmt.Errorf("Paseo MCP 配置重复")
			}
			endpoint = fromStdin
			o.paseoInInitialize = true
		} else {
			o.stdin = io.MultiReader(bytes.NewReader(line), input)
		}
	}
	if endpoint == nil {
		return nil, paseo.ErrMissingConfig
	}
	return endpoint, nil
}

func (o *Options) awaitsClaudeInitialize() bool {
	if o.Profile.Telemetry != "claude" {
		return false
	}
	for _, arg := range append(append([]string(nil), o.Profile.Args...), o.Args...) {
		switch arg {
		case "--":
			return false
		case "--await-initialize":
			return true
		}
	}
	return false
}

func readInitializeLine(input *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := input.ReadSlice('\n')
		if len(line)+len(part) > startupBufferLimit {
			return nil, fmt.Errorf("Claude initialize 请求超过 8 MiB")
		}
		line = append(line, part...)
		switch err {
		case nil:
			return line, nil
		case bufio.ErrBufferFull:
			continue
		default:
			return nil, fmt.Errorf("读取 Claude initialize 请求失败: %w", err)
		}
	}
}
