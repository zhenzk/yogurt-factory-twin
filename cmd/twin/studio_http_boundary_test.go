package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestStudioHTTPBoundaryActualLoopback(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	t.Setenv("RENDER", "")
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	s := &Server{db: db, root: "../.."}
	server := httptest.NewServer(http.HandlerFunc(s.route))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	body := "{\"Name\":\"synthetic-only origin probe\",\"CellSize\":10,\"GroundColor\":\"#87958e\",\"Workshops\":[]}"
	request := func(method, host, origin, site, content, token, forward string, want int) {
		var reader io.Reader
		if method == "POST" {
			reader = strings.NewReader(body)
		}
		r, e := http.NewRequest(method, server.URL+"/api/studio/factories", reader)
		if e != nil {
			t.Fatal(e)
		}
		if host != "" {
			r.Host = host
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		if content != "" {
			r.Header.Set("Content-Type", content)
		}
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		if forward != "" {
			r.Header.Set("X-Forwarded-Proto", forward)
		}
		res, e := server.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("%s host=%s origin=%s site=%s content=%s: got %d want %d %s", method, host, origin, site, content, res.StatusCode, want, b)
		}
	}
	count := func(want int) {
		var n int
		if e := db.QueryRow("SELECT count(*) FROM studio_factories").Scan(&n); e != nil || n != want {
			t.Fatalf("factory count %d expected %d error %v", n, want, e)
		}
	}
	request("POST", "", "https://untrusted.example", "cross-site", "text/plain", "", "", 403)
	request("POST", "", "null", "", "application/json", "", "", 403)
	request("POST", "untrusted.example", "", "", "application/json", "", "", 403)
	request("GET", "untrusted.example", "", "", "", "", "", 403)
	request("POST", "localhost:1", "", "", "application/json", "", "", 403)
	request("POST", "", server.URL, "same-site", "application/json", "", "", 403)
	request("POST", "", server.URL, "cross-site", "application/json", "", "", 403)
	request("POST", "", "", "", "text/plain", "", "", 415)
	request("POST", "", "", "", "application/x-www-form-urlencoded", "", "", 415)
	request("POST", "", "", "", "", "", "", 415)
	request("POST", "", "", "", "application/json", "", "http", 403)
	count(0)
	request("POST", "", server.URL, "same-origin", "application/json; charset=utf-8", "", "", 201)
	request("POST", "localhost:"+u.Port(), "http://localhost:"+u.Port(), "same-origin", "application/json", "", "", 201)
	request("POST", "", "", "", "application/json", "", "", 201)
	count(3)
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-boundary-admin")
	request("POST", "plant.internal", "http://plant.internal", "same-origin", "application/json", "fixture-boundary-admin", "", 201)
	request("POST", "plant.internal", "https://plant.internal", "same-origin", "application/json", "fixture-boundary-admin", "https", 201)
	request("POST", "plant.internal", "https://untrusted.example", "cross-site", "application/json", "fixture-boundary-admin", "https", 403)
	request("POST", "plant.internal", "http://plant.internal", "same-origin", "application/json", "", "", 403)
	count(5)
}
func TestStudioMockDuplicateFields(t *testing.T) {
	good := "{\"Schema\":1,\"Quality\":\"good\",\"Fraction\":0.25,\"At\":\"2026-01-01T00:00:00Z\",\"Alarm\":false}"
	if !studioMockStrictJSON([]byte(good)) {
		t.Fatal("valid fixed JSON rejected")
	}
	for _, bad := range []string{
		strings.Replace(good, "\"Fraction\":0.25", "\"Fraction\":6,\"Fraction\":0.25", 1),
		strings.Replace(good, "\"Fraction\":0.25", "\"fraction\":0.25", 1),
		strings.Replace(good, "\"Alarm\":false", "\"Alarm\":null", 1),
		strings.Replace(good, "\"Alarm\":false", "\"Alarm\":false,\"Unknown\":0", 1),
		strings.Replace(good, ",\"Alarm\":false", "", 1),
		good + " {}",
	} {
		if studioMockStrictJSON([]byte(bad)) {
			t.Fatalf("invalid fixed JSON accepted: %s", bad)
		}
	}
}
