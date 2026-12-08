package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type harness struct {
	t    *testing.T
	srv  *Server
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "coop-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>ui</title>")}}
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return time.Date(2026, 4, 25, 9, 0, 0, 0, time.Local) }
	return &harness{t: t, srv: srv, path: path}
}

func (h *harness) do(method, target, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	return rec
}

func (h *harness) ok(method, target, body string) map[string]any {
	h.t.Helper()
	rec := h.do(method, target, body)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			h.t.Fatal(err)
		}
	}
	return out
}

const allRules = `{"reserve":"10","etf":"10","cdf":"3","optional":"7","reserveMin":"10","reserveMinFirst5":"50","etfMax":"10","cdfMin":"3","optionalMax":"7","etfFederation":"50","iscShare":"30","iscRateCap":"10"}`

// seed builds the worked example through the API, the way the interface does.
func (h *harness) seed() {
	h.ok("PUT", "/api/settings", `{"coop":{"name":"Sample Farmers MPC","cdaRegNo":"9520-0000","registeredOn":"2018-03-15","fyEndMonth":12}}`)
	for _, m := range []string{
		`{"id":"M-001","name":"Ana Reyes","joinedOn":"2018-03-15","leftOn":"","note":""}`,
		`{"id":"M-002","name":"Ben Cruz","joinedOn":"2019-01-10","leftOn":"","note":""}`,
		`{"id":"M-003","name":"Carla Santos","joinedOn":"2025-07-01","leftOn":"","note":""}`,
	} {
		h.ok("PUT", "/api/member", m)
	}
	for _, tx := range []string{
		`{"memberId":"M-001","date":"2018-03-15","kind":"subscription","amount":"100,000","ref":""}`,
		`{"memberId":"M-001","date":"2018-03-15","kind":"payment","amount":"100,000","ref":"OR-1"}`,
		`{"memberId":"M-002","date":"2019-01-10","kind":"subscription","amount":"80,000","ref":""}`,
		`{"memberId":"M-002","date":"2019-01-10","kind":"payment","amount":"50,000","ref":"OR-2"}`,
		`{"memberId":"M-003","date":"2025-07-01","kind":"subscription","amount":"60000","ref":""}`,
		`{"memberId":"M-003","date":"2025-07-10","kind":"payment","amount":"60000.00","ref":"OR-3"}`,
	} {
		h.ok("POST", "/api/txn", tx)
	}
	h.ok("PUT", "/api/year", `{"fiscalYear":2025,"netSurplus":"120,000","nonMemberPatronage":"250,000",
		"patronage":{"M-001":"400,000","M-002":"200,000","M-003":"150,000"},"rules":`+allRules+`,"nonMemberToReserve":true}`)
}

func TestWorkedExampleThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	h.seed()

	state := h.ok("GET", "/api/state", "")
	if state["currentFiscalYear"].(float64) != 2025 || state["today"] != "2026-04-25" {
		t.Errorf("state = %v / %v", state["currentFiscalYear"], state["today"])
	}

	alloc := h.ok("GET", "/api/allocation?fy=2025", "")
	a, ok := alloc["allocation"].(map[string]any)
	if !ok {
		t.Fatalf("no allocation: %v", alloc["problems"])
	}
	if a["iscPool"].(float64) != 18_000_00 || a["memberPrPool"].(float64) != 49_500_00 || a["nonMemberRefund"].(float64) != 16_500_00 {
		t.Errorf("pools: isc %v pr %v nm %v", a["iscPool"], a["memberPrPool"], a["nonMemberRefund"])
	}

	rec := h.do("GET", "/api/allocation.csv?fy=2025", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "M-001,Ana Reyes,100000.00,400000.00,10000.00,26400.00,36400.00") {
		t.Errorf("CSV %d:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "surplus-allocation-fy2025.csv") {
		t.Error("CSV has no file name")
	}

	cal := h.ok("GET", "/api/calendar?fy=2025", "")
	counts := cal["counts"].(map[string]any)
	if counts["overdue"].(float64) != 1 || counts["urgent"].(float64) != 5 {
		t.Errorf("calendar counts = %v", counts)
	}

	capital := h.ok("GET", "/api/capital?asOf=2025-12-31", "")
	if capital["totalPaidUp"].(float64) != 210_000_00 {
		t.Errorf("paid up = %v", capital["totalPaidUp"])
	}

	ledger := h.ok("GET", "/api/member-ledger?id=M-003", "")
	if len(ledger["lines"].([]any)) != 2 {
		t.Errorf("ledger = %v", ledger)
	}
	if rec := h.do("GET", "/api/member-ledger?id=NOPE", ""); rec.Code != 404 {
		t.Errorf("unknown member ledger: %d", rec.Code)
	}

	year := h.ok("GET", "/api/year?fy=2025", "")
	if len(year["basis"].([]any)) != 3 || year["firstFiveYears"] != false {
		t.Errorf("year = %v", year)
	}

	// Everything survived to disk: a fresh store reads the same register.
	store, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	h2 := &harness{t: t, srv: NewServer(store, fstest.MapFS{}), path: h.path}
	h2.srv.now = h.srv.now
	again := h2.ok("GET", "/api/allocation?fy=2025", "")
	if again["allocation"].(map[string]any)["iscPool"].(float64) != 18_000_00 {
		t.Error("allocation changed after reload")
	}
	info, err := os.Stat(h.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode = %v", info.Mode().Perm())
	}
}

func TestAllocationProblemsAreShownNotThrown(t *testing.T) {
	h := newHarness(t)
	h.seed()
	bad := strings.Replace(allRules, `"reserve":"10"`, `"reserve":"5"`, 1)
	h.ok("PUT", "/api/year", `{"fiscalYear":2025,"netSurplus":"120000","nonMemberPatronage":"0","patronage":{"M-001":"1"},"rules":`+bad+`,"nonMemberToReserve":true}`)
	out := h.ok("GET", "/api/allocation?fy=2025", "")
	if out["allocation"] != nil || len(out["problems"].([]any)) != 1 {
		t.Errorf("out = %v", out)
	}
	if rec := h.do("GET", "/api/allocation.csv?fy=2025", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("CSV of a broken allocation: %d", rec.Code)
	}
	// A year with nothing entered says so.
	out = h.ok("GET", "/api/allocation?fy=2024", "")
	if !strings.Contains(out["problems"].([]any)[0].(string), "no net surplus") {
		t.Errorf("empty year: %v", out["problems"])
	}
}

func TestBadInputIsRefused(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cases := []struct {
		method, target, body string
		want                 int
	}{
		{"POST", "/api/txn", `{"memberId":"M-002","date":"2025-01-01","kind":"payment","amount":"30000.01","ref":""}`, 400},
		{"POST", "/api/txn", `{"memberId":"M-002","date":"2025-01-01","kind":"payment","amount":"12.345","ref":""}`, 400},
		{"POST", "/api/txn", `{"memberId":"M-002","date":"2025-01-01","kind":"bonus","amount":"1","ref":""}`, 400},
		{"POST", "/api/txn", `{"memberId":"M-002","date":"01/01/2025","kind":"payment","amount":"1","ref":""}`, 400},
		{"POST", "/api/txn", `{"memberId":"M-002","surprise":true}`, 400},
		{"PUT", "/api/year", `{"fiscalYear":2025,"netSurplus":"1","nonMemberPatronage":"0","patronage":{},"rules":{"reserve":"10"},"nonMemberToReserve":true}`, 400},
		{"PUT", "/api/year", `{"fiscalYear":2025,"netSurplus":"1","nonMemberPatronage":"0","patronage":{"X-9":"5"},"rules":` + allRules + `,"nonMemberToReserve":true}`, 400},
		{"PUT", "/api/settings", `{"coop":{"name":"x","cdaRegNo":"","registeredOn":"","fyEndMonth":13}}`, 400},
		{"PUT", "/api/settings", `{"tiers":[0]}`, 400},
		{"PUT", "/api/settings", `{"limits":{"maxHolding":"150","minPaidUpOfSubscribed":"25","minPaidUp":"15000"}}`, 400},
		{"PUT", "/api/filing", `{"obligationId":"nope","fiscalYear":2025,"filedOn":"2026-01-01","ref":""}`, 400},
		{"DELETE", "/api/member?id=M-001", "", 409},
		{"DELETE", "/api/txn?id=x", "", 400},
		{"DELETE", "/api/filing?id=capr&fy=2025", "", 404},
		{"DELETE", "/api/obligation?id=nope", "", 404},
		{"GET", "/api/calendar?fy=abc", "", 400},
		{"GET", "/api/capital?asOf=tomorrow", "", 400},
	}
	for _, c := range cases {
		if rec := h.do(c.method, c.target, c.body); rec.Code != c.want {
			t.Errorf("%s %s %s: %d %s", c.method, c.target, c.body, rec.Code, rec.Body.String())
		}
	}
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	h := newHarness(t)
	req := httptest.NewRequest("PUT", "/api/member", strings.NewReader(`{"id":"X","name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/txn", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain body: %d", rec.Code)
	}
	req = httptest.NewRequest("PUT", "/api/member", strings.NewReader(`{"id":"M-9","name":"x","joinedOn":"","leftOn":"","note":""}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://example.com") // httptest's Host
	rec = httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("same origin refused: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFilingsObligationsAndICS(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.ok("PUT", "/api/filing", `{"obligationId":"capr","fiscalYear":2025,"filedOn":"2026-04-20","ref":"CAPR-25"}`)
	h.ok("PUT", "/api/obligation", `{"id":"cda-coc","title":"CDA Certificate of Compliance","authority":"CDA","kind":"dated","offsetDays":0,"dueOn":"2026-05-15","basis":"own certificate","checked":false,"note":""}`)
	cal := h.ok("GET", "/api/calendar?fy=2025", "")
	counts := cal["counts"].(map[string]any)
	if counts["filed"].(float64) != 1 || counts["noDate"].(float64) != 1 {
		t.Errorf("counts = %v", counts)
	}
	rec := h.do("GET", "/api/calendar.ics?fy=2025", "")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/calendar") ||
		!strings.Contains(body, "UID:cda-coc-fy2025@") || strings.Contains(body, "UID:capr-fy2025@") {
		t.Errorf("ICS %d:\n%s", rec.Code, body)
	}
	h.ok("DELETE", "/api/filing?id=capr&fy=2025", "")
	h.ok("DELETE", "/api/obligation?id=bir-cte", "")
	state := h.ok("GET", "/api/state", "")
	if n := len(state["obligations"].([]any)); n != 8 {
		t.Errorf("obligations = %d", n)
	}
	h.ok("PUT", "/api/settings", `{"tiers":[14,90,14],"limits":{"maxHolding":"10","minPaidUpOfSubscribed":"25","minPaidUp":"15,000"}}`)
	state = h.ok("GET", "/api/state", "")
	if tiers := state["tiers"].([]any); len(tiers) != 2 || tiers[0].(float64) != 90 {
		t.Errorf("tiers = %v", tiers)
	}
	if rec := h.do("GET", "/", ""); rec.Code != 200 || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("ui: %d", rec.Code)
	}
}

func TestStoreRefusesACorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("corrupt data file opened")
	}
	// A missing file is an empty register, and nothing is written until a save.
	missing := filepath.Join(t.TempDir(), "none.json")
	if _, err := OpenStore(missing); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Error("opening created the file")
	}
}
