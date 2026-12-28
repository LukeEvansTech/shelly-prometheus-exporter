package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestExpectedDeviceRealm(t *testing.T) {
	for _, tc := range []struct {
		name, expected, realm string
		accept                bool
	}{
		{"match", "unit", "unit", true},
		{"manual", "", "unit", true},
		{"different", "unit", "other", false},
		{"missing", "unit", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Header.Get("Authorization") != "" {
					_, _ = w.Write([]byte("{}"))
					return
				}
				w.Header().Set("WWW-Authenticate", `Digest realm="`+tc.realm+`", nonce="test"`)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer srv.Close()
			c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "admin", strings.Repeat("a", 8), time.Second)
			c.ExpectedDeviceID = tc.expected
			var result map[string]any
			err := c.FetchData(t.Context(), "/", &result)
			if tc.accept {
				if err != nil || requests.Load() != 2 || c.auth == nil {
					t.Fatal("expected one signed retry")
				}
			} else if err == nil || requests.Load() != 1 || c.auth != nil {
				t.Fatal("unexpected retry or cached challenge")
			}
		})
	}
}

func TestRejectedReplacementClearsChallenge(t *testing.T) {
	c := &APIClient{ExpectedDeviceID: "unit"}
	if err := c.setChallenge(`Digest realm="unit", nonce="first"`); err != nil {
		t.Fatal(err)
	}
	if err := c.setChallenge(`Digest realm="other", nonce="second"`); err == nil || c.auth != nil {
		t.Fatal("expected a new session after a changed realm")
	}
}

func TestExpectedDeviceFinalRejection(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.Header().Set("WWW-Authenticate", `Digest realm="unit", nonce="first"`)
			w.WriteHeader(http.StatusUnauthorized)
		case 2:
			if r.Header.Get("Authorization") == "" {
				t.Error("expected an authenticated retry")
			}
			w.Header().Set("WWW-Authenticate", `Digest realm="other", nonce="second"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			if r.Header.Get("Authorization") != "" {
				t.Error("expected a fresh session")
			}
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()
	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "admin", strings.Repeat("a", 8), time.Second)
	c.ExpectedDeviceID = "unit"
	var result map[string]any
	if err := c.FetchData(t.Context(), "/", &result); err == nil || requests.Load() != 2 || c.auth != nil {
		t.Fatal("expected the retry to end the session")
	}
	if err := c.FetchData(t.Context(), "/", &result); err != nil || requests.Load() != 3 {
		t.Fatal("expected one new request")
	}
}
