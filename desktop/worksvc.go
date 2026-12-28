package main

import (
	"encoding/json"
	"github.com/sushidev-team/lola/internal/protocol"
)

// Work returns the versioned work snapshot without crossing a JS number boundary for request IDs.
func (s *DaemonService) Work() (string, error) {
	var raw json.RawMessage
	err := call(protocol.Request{Cmd: "work"}, shortTimeout, &raw)
	return string(raw), err
}

// WorkChange queues model turns and launches. A successful response means durable acceptance.
func (s *DaemonService) WorkChange(payload string) (string, error) {
	var raw json.RawMessage
	err := call(protocol.Request{Cmd: "workChange", Args: json.RawMessage(payload)}, shortTimeout, &raw)
	return string(raw), err
}
