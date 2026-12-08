package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/cda-coop-compliance-surplus-ledger/internal/coop"
)

// maxBodyBytes caps every request body; the interface never sends anything
// near it.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin on the loopback address; there is no outbound
// request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A page on another site open in the same browser must not be able to
	// write to the register: refuse a foreign Origin, and refuse a body that
	// is not JSON (a cross-site form can only send text/plain or form data).
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		writeError(w, http.StatusForbidden, errors.New("requests from another site are refused"))
		return
	}
	if (r.Method == http.MethodPost || r.Method == http.MethodPut) &&
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("send JSON"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/calendar", s.handleCalendar)
	s.mux.HandleFunc("GET /api/calendar.ics", s.handleCalendarICS)
	s.mux.HandleFunc("GET /api/capital", s.handleCapital)
	s.mux.HandleFunc("GET /api/member-ledger", s.handleMemberLedger)
	s.mux.HandleFunc("GET /api/year", s.handleYear)
	s.mux.HandleFunc("GET /api/allocation", s.handleAllocation)
	s.mux.HandleFunc("GET /api/allocation.csv", s.handleAllocationCSV)

	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/obligation", s.handlePutObligation)
	s.mux.HandleFunc("DELETE /api/obligation", s.handleDeleteObligation)
	s.mux.HandleFunc("PUT /api/filing", s.handlePutFiling)
	s.mux.HandleFunc("DELETE /api/filing", s.handleDeleteFiling)
	s.mux.HandleFunc("PUT /api/member", s.handlePutMember)
	s.mux.HandleFunc("DELETE /api/member", s.handleDeleteMember)
	s.mux.HandleFunc("POST /api/txn", s.handlePostTxn)
	s.mux.HandleFunc("DELETE /api/txn", s.handleDeleteTxn)
	s.mux.HandleFunc("PUT /api/year", s.handlePutYear)
}

func (s *Server) today() coop.Date { return coop.FromTime(s.now()) }

// ---------- reads ----------

type stateResponse struct {
	Today       coop.Date          `json:"today"`
	DataFile    string             `json:"dataFile"`
	CurrentFY   int                `json:"currentFiscalYear"`
	Coop        coop.Coop          `json:"coop"`
	Tiers       coop.Tiers         `json:"tiers"`
	Limits      coop.CapitalLimits `json:"limits"`
	Obligations []coop.Obligation  `json:"obligations"`
	Members     []coop.Member      `json:"members"`
	Years       []int              `json:"years"`
	Defaults    defaultsInfo       `json:"defaults"`
}

type defaultsInfo struct {
	Rules  coop.AllocationRules `json:"rules"`
	Limits coop.CapitalLimits   `json:"limits"`
	Tiers  coop.Tiers           `json:"tiers"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    s.today(),
		DataFile: s.store.Path(),
		Years:    []int{},
		Defaults: defaultsInfo{Rules: coop.DefaultAllocationRules(), Limits: coop.DefaultCapitalLimits(), Tiers: coop.DefaultTiers()},
	}
	s.store.Read(func(reg *coop.Register) {
		out.CurrentFY = reg.CurrentFiscalYear(out.Today)
		out.Coop = reg.Coop
		out.Tiers = reg.Tiers
		out.Limits = reg.Limits
		out.Obligations = append([]coop.Obligation{}, reg.Obligations...)
		out.Members = append([]coop.Member{}, reg.Members...)
		for _, y := range reg.Years {
			out.Years = append(out.Years, y.FiscalYear)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type calendarResponse struct {
	FiscalYear coop.FiscalYear    `json:"fiscalYear"`
	AsOf       coop.Date          `json:"asOf"`
	Rows       []coop.CalendarRow `json:"rows"`
	Counts     coop.Counts        `json:"counts"`
}

func (s *Server) calendar(r *http.Request) (calendarResponse, error) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		return calendarResponse{}, err
	}
	var out calendarResponse
	var fyErr error
	s.store.Read(func(reg *coop.Register) {
		label, err := fyParam(r, reg.CurrentFiscalYear(asOf))
		if err != nil {
			fyErr = err
			return
		}
		out.FiscalYear = reg.FiscalYear(label)
		out.AsOf = asOf
		out.Rows = coop.Calendar(reg.Obligations, reg.Filings, out.FiscalYear, asOf, reg.Tiers)
	})
	out.Counts = coop.Count(out.Rows)
	return out, fyErr
}

func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	out, err := s.calendar(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCalendarICS(w http.ResponseWriter, r *http.Request) {
	out, err := s.calendar(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var name string
	var tiers coop.Tiers
	s.store.Read(func(reg *coop.Register) { name, tiers = reg.Coop.Name, reg.Tiers })
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cda-calendar-fy%d.ics"`, out.FiscalYear.Label))
	_ = coop.WriteICS(w, name, out.Rows, tiers, s.now())
}

func (s *Server) handleCapital(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out coop.CapitalSummary
	s.store.Read(func(reg *coop.Register) {
		out = coop.SummariseCapital(reg.Members, reg.Ledger, asOf, reg.Limits)
	})
	writeJSON(w, http.StatusOK, out)
}

type memberLedgerResponse struct {
	Member coop.Member             `json:"member"`
	Lines  []coop.MemberLedgerLine `json:"lines"`
}

func (s *Server) handleMemberLedger(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var out memberLedgerResponse
	found := false
	s.store.Read(func(reg *coop.Register) {
		out.Member, found = reg.FindMember(id)
		out.Lines = reg.MemberLedger(id)
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no member %s", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type yearResponse struct {
	Year           coop.Year          `json:"year"`
	FiscalYear     coop.FiscalYear    `json:"fiscalYear"`
	FirstFiveYears bool               `json:"firstFiveYears"`
	Basis          []coop.MemberBasis `json:"basis"`
}

func (s *Server) handleYear(w http.ResponseWriter, r *http.Request) {
	var out yearResponse
	var fyErr error
	s.store.Read(func(reg *coop.Register) {
		label, err := fyParam(r, reg.CurrentFiscalYear(s.today()))
		if err != nil {
			fyErr = err
			return
		}
		out.Year = reg.GetYear(label)
		out.FiscalYear = reg.FiscalYear(label)
		in := reg.AllocationInputFor(label)
		out.FirstFiveYears = in.FirstFiveYears
		out.Basis = in.Members
	})
	if fyErr != nil {
		writeError(w, http.StatusBadRequest, fyErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type allocationResponse struct {
	FiscalYear     coop.FiscalYear  `json:"fiscalYear"`
	FirstFiveYears bool             `json:"firstFiveYears"`
	Allocation     *coop.Allocation `json:"allocation"`
	Problems       []string         `json:"problems"`
}

func (s *Server) allocation(r *http.Request) (allocationResponse, string, error) {
	var out allocationResponse
	var name string
	var fyErr error
	var in coop.AllocationInput
	s.store.Read(func(reg *coop.Register) {
		label, err := fyParam(r, reg.CurrentFiscalYear(s.today()))
		if err != nil {
			fyErr = err
			return
		}
		name = reg.Coop.Name
		out.FiscalYear = reg.FiscalYear(label)
		in = reg.AllocationInputFor(label)
	})
	if fyErr != nil {
		return out, "", fyErr
	}
	out.FirstFiveYears = in.FirstFiveYears
	out.Problems = []string{}
	a, err := coop.Allocate(in)
	var rulesErr *coop.RulesError
	switch {
	case errors.As(err, &rulesErr):
		out.Problems = rulesErr.Problems
	case err != nil:
		out.Problems = []string{err.Error()}
	default:
		out.Allocation = &a
	}
	return out, name, nil
}

// handleAllocation answers 200 even when the year cannot be allocated: the
// reasons are the answer, and the interface shows them in place.
func (s *Server) handleAllocation(w http.ResponseWriter, r *http.Request) {
	out, _, err := s.allocation(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAllocationCSV(w http.ResponseWriter, r *http.Request) {
	out, name, err := s.allocation(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if out.Allocation == nil {
		writeError(w, http.StatusUnprocessableEntity, errors.New(strings.Join(out.Problems, " ")))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="surplus-allocation-fy%d.csv"`, out.FiscalYear.Label))
	_ = coop.WriteAllocationCSV(w, name, out.FiscalYear.Label, *out.Allocation)
}

// ---------- writes ----------

// settingsRequest takes the capital limits as typed text — a percentage and
// an amount in pesos — so no float ever carries a peso figure.
type settingsRequest struct {
	Coop   *coop.Coop     `json:"coop"`
	Tiers  coop.Tiers     `json:"tiers"`
	Limits *limitsRequest `json:"limits"`
}

type limitsRequest struct {
	MaxHolding            string `json:"maxHolding"`
	MinPaidUpOfSubscribed string `json:"minPaidUpOfSubscribed"`
	MinPaidUp             string `json:"minPaidUp"`
}

func (l limitsRequest) parse() (coop.CapitalLimits, error) {
	var out coop.CapitalLimits
	var err error
	if out.MaxHoldingBps, err = coop.ParsePercent(l.MaxHolding); err != nil {
		return out, err
	}
	if out.MinPaidUpOfSubscribedBps, err = coop.ParsePercent(l.MinPaidUpOfSubscribed); err != nil {
		return out, err
	}
	if out.MinPaidUp, err = coop.ParsePesos(l.MinPaidUp); err != nil {
		return out, err
	}
	if out.MaxHoldingBps > 10000 || out.MinPaidUpOfSubscribedBps > 10000 || out.MinPaidUp < 0 {
		return out, errors.New("percentages must be 0% to 100% and the minimum capital zero or more")
	}
	return out, nil
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *coop.Register) error {
		if in.Coop != nil {
			c := *in.Coop
			c.Name = strings.TrimSpace(c.Name)
			c.CDARegNo = strings.TrimSpace(c.CDARegNo)
			if c.FYEndMonth < 1 || c.FYEndMonth > 12 {
				return errors.New("the fiscal year must end in a month from 1 to 12")
			}
			reg.Coop = c
		}
		if in.Tiers != nil {
			if err := in.Tiers.Validate(); err != nil {
				return err
			}
			reg.Tiers = in.Tiers.Normalise()
		}
		if in.Limits != nil {
			limits, err := in.Limits.parse()
			if err != nil {
				return err
			}
			reg.Limits = limits
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutObligation(w http.ResponseWriter, r *http.Request) {
	var in coop.Obligation
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved coop.Obligation
	if err := s.store.Write(func(reg *coop.Register) error {
		var err error
		saved, err = reg.PutObligation(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteObligation(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *coop.Register) error { return reg.RemoveObligation(id) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutFiling(w http.ResponseWriter, r *http.Request) {
	var in coop.Filing
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *coop.Register) error { return reg.SetFiling(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handleDeleteFiling(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	fy, err := strconv.Atoi(r.URL.Query().Get("fy"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("give the fiscal year"))
		return
	}
	if err := s.store.Write(func(reg *coop.Register) error {
		if !reg.ClearFiling(id, fy) {
			return fmt.Errorf("%s is not marked filed for FY %d", id, fy)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": id, "fiscalYear": fy})
}

func (s *Server) handlePutMember(w http.ResponseWriter, r *http.Request) {
	var in coop.Member
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved coop.Member
	if err := s.store.Write(func(reg *coop.Register) error {
		var err error
		saved, err = reg.PutMember(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *coop.Register) error { return reg.RemoveMember(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type txnRequest struct {
	MemberID string    `json:"memberId"`
	Date     coop.Date `json:"date"`
	Kind     string    `json:"kind"`
	Amount   string    `json:"amount"`
	Ref      string    `json:"ref"`
}

func (s *Server) handlePostTxn(w http.ResponseWriter, r *http.Request) {
	var in txnRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	kind, err := coop.ParseTxnKind(in.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := coop.ParsePesos(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved coop.ShareTxn
	if err := s.store.Write(func(reg *coop.Register) error {
		var err error
		saved, err = reg.AddTxn(coop.ShareTxn{MemberID: in.MemberID, Date: in.Date, Kind: kind, Amount: amount, Ref: in.Ref})
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteTxn(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("give the ledger entry number"))
		return
	}
	if err := s.store.Write(func(reg *coop.Register) error { return reg.RemoveTxn(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": id})
}

// yearRequest carries every amount and percentage as the text the treasurer
// typed; the Go side parses it, so the browser never does peso arithmetic.
type yearRequest struct {
	FiscalYear         int               `json:"fiscalYear"`
	NetSurplus         string            `json:"netSurplus"`
	NonMemberPatronage string            `json:"nonMemberPatronage"`
	Patronage          map[string]string `json:"patronage"`
	Rules              map[string]string `json:"rules"`
	NonMemberToReserve bool              `json:"nonMemberToReserve"`
}

func (in yearRequest) parse() (coop.Year, error) {
	y := coop.Year{FiscalYear: in.FiscalYear, Patronage: map[string]coop.Centavos{}}
	var err error
	if y.NetSurplus, err = coop.ParsePesos(in.NetSurplus); err != nil {
		return y, fmt.Errorf("net surplus: %w", err)
	}
	if y.NonMemberPatronage, err = coop.ParsePesos(in.NonMemberPatronage); err != nil {
		return y, fmt.Errorf("non-member patronage: %w", err)
	}
	for id, raw := range in.Patronage {
		amount, err := coop.ParsePesos(raw)
		if err != nil {
			return y, fmt.Errorf("patronage for %s: %w", id, err)
		}
		y.Patronage[id] = amount
	}
	fields := map[string]*coop.Bps{
		"reserve": &y.Rules.ReserveBps, "etf": &y.Rules.ETFBps, "cdf": &y.Rules.CDFBps, "optional": &y.Rules.OptionalBps,
		"reserveMin": &y.Rules.ReserveMinBps, "reserveMinFirst5": &y.Rules.ReserveMinFirst5Bps,
		"etfMax": &y.Rules.ETFMaxBps, "cdfMin": &y.Rules.CDFMinBps, "optionalMax": &y.Rules.OptionalMaxBps,
		"etfFederation": &y.Rules.ETFFederationBps, "iscShare": &y.Rules.ISCShareBps, "iscRateCap": &y.Rules.ISCRateCapBps,
	}
	for key, raw := range in.Rules {
		target, ok := fields[key]
		if !ok {
			return y, fmt.Errorf("%q is not an allocation setting", key)
		}
		if *target, err = coop.ParsePercent(raw); err != nil {
			return y, fmt.Errorf("%s: %w", key, err)
		}
	}
	for key := range fields {
		if _, ok := in.Rules[key]; !ok {
			return y, fmt.Errorf("the allocation setting %q is missing", key)
		}
	}
	y.Rules.NonMemberToReserve = in.NonMemberToReserve
	return y, nil
}

func (s *Server) handlePutYear(w http.ResponseWriter, r *http.Request) {
	var in yearRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	y, err := in.parse()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *coop.Register) error { return reg.PutYear(y) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, y)
}

// ---------- plumbing ----------

func (s *Server) asOfParam(r *http.Request) (coop.Date, error) {
	parsed, err := coop.ParseDate(r.URL.Query().Get("asOf"))
	if err != nil {
		return coop.Date{}, err
	}
	if parsed.Zero() {
		return s.today(), nil
	}
	return parsed, nil
}

func fyParam(r *http.Request, fallback int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("fy"))
	if raw == "" {
		return fallback, nil
	}
	fy, err := strconv.Atoi(raw)
	if err != nil || fy < 1900 || fy > 2200 {
		return 0, fmt.Errorf("%q is not a fiscal year this tool handles", raw)
	}
	return fy, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
