package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/server/servertest"
)

func TestContractResponseShapes(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cl := http.Client{}

	for _, ri := range server.Routes() {
		ri := ri
		if !strings.HasPrefix(ri.Pattern, "GET ") {
			continue
		}
		path := strings.TrimPrefix(ri.Pattern, "GET ")
		if strings.Contains(path, "{") || path == "/api/session" {
			continue
		}
		if ri.RespType == nil {
			continue
		}

		t.Run(ri.Pattern, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, base+path, nil)
			if err != nil {
				t.Fatalf("build request: %v", err)
			}
			resp, err := cl.Do(req)
			if err != nil {
				t.Fatalf("GET %s: %v", path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: status %d, want 200", path, resp.StatusCode)
			}

			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("GET %s: decode body: %v", path, err)
			}

			for _, violation := range servertest.Shape(ri.RespType, body, "") {
				t.Errorf("GET %s: shape: %s", path, violation)
			}
		})
	}
}
