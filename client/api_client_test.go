package client

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// parseDigestHeader extracts the fields of a Digest Authorization header using
// the same regex the client uses to parse challenges.
func parseDigestHeader(h string) map[string]string {
	out := map[string]string{}
	for _, m := range digestFieldRe.FindAllStringSubmatch(h, -1) {
		v := m[2]
		if v == "" {
			v = m[3]
		}
		out[strings.ToLower(m[1])] = v
	}
	return out
}

// validDigest independently recomputes the RFC digest response from the
// header the client sent and reports whether it matches (i.e. the client
// authenticated correctly).
func validDigest(header, method, realm, nonce, user, pass string) bool {
	f := parseDigestHeader(header)
	if f["username"] != user || f["realm"] != realm || f["nonce"] != nonce || f["qop"] != "auth" {
		return false
	}
	ha1 := sha256hex(user + ":" + realm + ":" + pass)
	ha2 := sha256hex(method + ":" + f["uri"])
	want := sha256hex(strings.Join([]string{ha1, nonce, f["nc"], f["cnonce"], "auth", ha2}, ":"))
	return f["response"] == want
}

func TestFetchDataDigestAuth(t *testing.T) {
	const realm, nonce, user, pass = "shellyplugus-test", "deadbeefnonce", "admin", "test-password"
	var authed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		if authz == "" || !validDigest(authz, r.Method, realm, nonce, user, pass) {
			w.Header().Set("WWW-Authenticate",
				`Digest qop="auth", realm="`+realm+`", nonce="`+nonce+`", algorithm=SHA-256`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		authed = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"value":42}`))
	}))
	defer srv.Close()

	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), user, pass, 5*time.Second)
	var out struct {
		Value int `json:"value"`
	}
	if err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out); err != nil {
		t.Fatalf("FetchData: %v", err)
	}
	if out.Value != 42 {
		t.Fatalf("value = %d, want 42", out.Value)
	}
	if !authed {
		t.Fatal("server never accepted a valid digest response")
	}
}

// After the first challenge the client should reuse the cached nonce and send
// Authorization up front (with an incrementing nc), not re-challenge.
func TestFetchDataReusesCachedChallenge(t *testing.T) {
	const realm, nonce, user, pass = "shelly-test", "noncevalue", "admin", "test-pw"
	challenges := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		if authz == "" || !validDigest(authz, r.Method, realm, nonce, user, pass) {
			challenges++
			w.Header().Set("WWW-Authenticate",
				`Digest qop="auth", realm="`+realm+`", nonce="`+nonce+`", algorithm=SHA-256`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), user, pass, 5*time.Second)
	var out map[string]any
	for i := 0; i < 3; i++ {
		if err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if challenges != 1 {
		t.Fatalf("got %d challenges, want exactly 1 (nonce should be cached and reused)", challenges)
	}
}

func TestFetchDataNoPasswordSendsNoAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected Authorization header when no password configured")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"value":7}`))
	}))
	defer srv.Close()

	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "", "", 5*time.Second)
	var out struct {
		Value int `json:"value"`
	}
	if err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out); err != nil {
		t.Fatalf("FetchData: %v", err)
	}
	if out.Value != 7 {
		t.Fatalf("value = %d, want 7", out.Value)
	}
}

func TestFetchDataWrongPasswordSurfacesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Always reject - simulates a bad password.
		w.Header().Set("WWW-Authenticate",
			`Digest qop="auth", realm="r", nonce="n", algorithm=SHA-256`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "admin", "wrong", 5*time.Second)
	var out map[string]any
	err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out)
	if err == nil {
		t.Fatal("expected an error for a rejected password, got nil")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected a 401 error, got: %v", err)
	}
}

// serve answers each path with a fixed body; anything else is a 404.
func serve(t *testing.T, bodies map[string]string) *APIClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.RequestURI()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "", "", time.Second)
}

func TestFetchDataErrors(t *testing.T) {
	c := serve(t, map[string]string{"/rpc/broken": `{"id":`, "/rpc/wrong-type": `{"id":"one"}`})
	for _, path := range []string{"/rpc/missing", "/rpc/broken", "/rpc/wrong-type"} {
		var out struct {
			ID int `json:"id"`
		}
		if err := c.FetchData(t.Context(), path, &out); err == nil {
			t.Errorf("%s: want an error, got %+v", path, out)
		}
	}

	c.BaseURL = "127.0.0.1:0"
	if err := c.FetchData(t.Context(), "/rpc/any", &struct{}{}); err == nil {
		t.Error("unreachable device: want an error")
	}
}

func TestFetchDataLimitsResponseSize(t *testing.T) {
	// reply returns a JSON object of exactly size bytes.
	reply := func(size int) string {
		const head, tail = `{"value":"`, `"}`
		return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
	}
	c := serve(t, map[string]string{
		"/rpc/under": reply(maxResponseBytes - 1),
		"/rpc/at":    reply(maxResponseBytes),
		"/rpc/over":  reply(maxResponseBytes + 1),
	})
	c.Client.Timeout = 5 * time.Second

	for _, path := range []string{"/rpc/under", "/rpc/at"} {
		var out struct {
			Value string `json:"value"`
		}
		if err := c.FetchData(t.Context(), path, &out); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if out.Value == "" {
			t.Errorf("%s: value not decoded", path)
		}
	}

	var out map[string]any
	err := c.FetchData(t.Context(), "/rpc/over", &out)
	if err == nil {
		t.Fatal("reply over the limit: want an error")
	}
	if !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("reply over the limit: want a size error, got: %v", err)
	}
}

type challengeBody struct {
	reader io.Reader
	read   int
	closed bool
}

func (b *challengeBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.read += n
	return n, err
}

func (b *challengeBody) Close() error {
	b.closed = true
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

// The body of a 401 is only drained up to the limit; the retry must still work
// when that body is longer.
func TestFetchDataRetriesAfterLongChallengeBody(t *testing.T) {
	const realm, nonce, user = "shelly", "long", "admin"
	pass := strings.Repeat("x", 12)
	body := &challengeBody{reader: strings.NewReader(strings.Repeat("x", 2*maxResponseBytes))}
	c := NewAPIClient("device", user, pass, 5*time.Second)
	c.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			header := make(http.Header)
			header.Set("WWW-Authenticate",
				`Digest qop="auth", realm="`+realm+`", nonce="`+nonce+`", algorithm=SHA-256`)
			return &http.Response{StatusCode: http.StatusUnauthorized, Header: header, Body: body}, nil
		}
		if !validDigest(auth, r.Method, realm, nonce, user, pass) {
			t.Error("invalid retry")
		}
		if !body.closed || body.read > maxResponseBytes {
			t.Errorf("challenge at retry: closed=%t bytes=%d", body.closed, body.read)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"value":42}`))}, nil
	})
	var out struct {
		Value int `json:"value"`
	}
	if err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out); err != nil {
		t.Fatalf("FetchData: %v", err)
	}
	if out.Value != 42 {
		t.Fatalf("value = %d, want 42", out.Value)
	}
}

func TestFetchDataLimitsDecompressedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		if _, err := io.WriteString(z, strings.Repeat(" ", maxResponseBytes-1)+"{}"); err != nil {
			t.Error(err)
		}
		if err := z.Close(); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "", "", 5*time.Second)
	err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &struct{}{})
	if err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("expected a size error after decompression, got %v", err)
	}
}

// unusedServer starts a server that must receive no request, and returns its URL.
// It would answer with valid JSON, so a client that reached it would succeed.
func unusedServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to the second server: %s %s", r.Method, r.URL.Path)
		_, _ = w.Write([]byte(`{"value":42}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchDataDoesNotFollowRedirects(t *testing.T) {
	for _, status := range []int{
		http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect,
	} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			second := unusedServer(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, second+"/rpc/Shelly.GetStatus", status)
			}))
			defer srv.Close()

			c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "", "", 5*time.Second)
			var out map[string]any
			err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out)
			if err == nil {
				t.Fatalf("want an error, got %v", out)
			}
			if !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("want a %d error, got: %v", status, err)
			}
		})
	}
}

// The reply to the retry after a digest challenge is treated the same way.
func TestFetchDataDoesNotFollowRedirectAfterDigestRetry(t *testing.T) {
	const realm, nonce, user = "shelly", "redirect", "admin"
	pass := strings.Repeat("x", 12)
	second := unusedServer(t)
	var authed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validDigest(r.Header.Get("Authorization"), r.Method, realm, nonce, user, pass) {
			w.Header().Set("WWW-Authenticate",
				`Digest qop="auth", realm="`+realm+`", nonce="`+nonce+`", algorithm=SHA-256`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		authed = true
		http.Redirect(w, r, second+"/rpc/Shelly.GetStatus", http.StatusFound)
	}))
	defer srv.Close()

	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), user, pass, 5*time.Second)
	var out map[string]any
	err := c.FetchData(t.Context(), "/rpc/Shelly.GetStatus", &out)
	if !authed {
		t.Fatal("server never accepted a valid digest response")
	}
	if err == nil {
		t.Fatalf("want an error, got %v", out)
	}
	if !strings.Contains(err.Error(), "302") {
		t.Fatalf("want a 302 error, got: %v", err)
	}
}

// A device forgets its nonces when it reboots. The client must answer the new
// challenge, with the request counter back at 1.
func TestFetchDataAnswersANewChallengeAfterReboot(t *testing.T) {
	nonce := "before"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !validDigest(auth, r.Method, "shelly", nonce, "admin", "secret") {
			w.Header().Set("WWW-Authenticate", `Digest qop="auth", realm="shelly", nonce="`+nonce+`", algorithm=SHA-256`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"nc":"` + parseDigestHeader(auth)["nc"] + `"}`))
	}))
	defer srv.Close()
	c := NewAPIClient(strings.TrimPrefix(srv.URL, "http://"), "admin", "secret", time.Second)

	for _, step := range []struct{ nonce, wantNC string }{
		{"before", "00000001"}, {"before", "00000002"}, {"after", "00000001"},
	} {
		nonce = step.nonce
		var out struct{ NC string }
		if err := c.FetchData(t.Context(), "/rpc/x", &out); err != nil {
			t.Fatalf("nonce %q: %v", step.nonce, err)
		}
		if out.NC != step.wantNC {
			t.Errorf("nonce %q: nc = %s, want %s", step.nonce, out.NC, step.wantNC)
		}
	}
}

func TestSetChallengeRejectsUnusableHeaders(t *testing.T) {
	for _, header := range []string{"", `Basic realm="shelly"`, `Digest realm="shelly"`, `Digest nonce="abc"`} {
		if err := NewAPIClient("h", "u", "p", time.Second).setChallenge(header); err == nil {
			t.Errorf("header %q: want an error", header)
		}
	}
}

func TestDiscoverComponents(t *testing.T) {
	c := serve(t, map[string]string{"/rpc/Shelly.GetStatus": `{
		"switch:10": {}, "switch:2": {}, "cover:0": {}, "input:0": {}, "sys": {"mac": "CC20"}, "switch:x": {}, "xswitch:1": {}}`})

	switches, covers, err := c.DiscoverComponents(t.Context(), "CC20")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(switches, []int{2, 10}) || !slices.Equal(covers, []int{0}) {
		t.Errorf("switches = %v, covers = %v; want [2 10] and [0]", switches, covers)
	}
}

func TestShellyGetConfigReadsNumberedComponents(t *testing.T) {
	c := serve(t, map[string]string{"/rpc/Shelly.GetConfig": `{
		"input:0": {"id": 0, "type": "switch"},
		"switch:1": {"id": 1, "in_mode": "follow", "auto_off_delay": 1.5},
		"sys": {"device": {"mac": "AABB"}},
		"script:1": {"id": 1}}`})

	var got ShellyGetConfigResponse
	if err := c.FetchData(t.Context(), "/rpc/Shelly.GetConfig", &got); err != nil {
		t.Fatal(err)
	}
	if got.Inputs["input:0"].Type != "switch" || got.Switches["switch:1"].AutoOffDelay != 1.5 || got.Sys.Device.MAC != "AABB" {
		t.Errorf("config not decoded: %+v", got)
	}

	if err := got.UnmarshalJSON([]byte(`{"switch:0": []}`)); err == nil {
		t.Error("a malformed switch must be an error")
	}
}
