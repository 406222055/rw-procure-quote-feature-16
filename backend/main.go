package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const listenAddr = "127.0.0.1:8331"

type PurchaseRequest struct {
	ID           string `json:"id"`
	ItemName     string `json:"itemName"`
	Quantity     int    `json:"quantity"`
	Unit         string `json:"unit"`
	BudgetCents  int    `json:"budgetCents"`
	RequiredDate string `json:"requiredDate"`
	Requester    string `json:"requester"`
	Note         string `json:"note"`
	Status       string `json:"status"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type ScoreBreakdown struct {
	PriceScore   float64 `json:"priceScore"`
	LeadScore    float64 `json:"leadScore"`
	PaymentScore float64 `json:"paymentScore"`
	Composite    float64 `json:"composite"`
}

type SupplierQuote struct {
	ID              string         `json:"id"`
	RequestID       string         `json:"requestId"`
	SupplierName    string         `json:"supplierName"`
	UnitPriceCents  int            `json:"unitPriceCents"`
	FreightCents    int            `json:"freightCents"`
	LeadDays        int            `json:"leadDays"`
	PaymentTerms    string         `json:"paymentTerms"`
	ValidUntil      string         `json:"validUntil"`
	Remark          string         `json:"remark"`
	CreatedAt       string         `json:"createdAt"`
	TotalCents      int            `json:"totalCents"`
	IsRecommended   bool           `json:"isRecommended"`
	IsBestComposite bool           `json:"isBestComposite"`
	Score           ScoreBreakdown `json:"score"`
	PaymentDays     int            `json:"paymentDays"`
}

type PurchaseOrder struct {
	ID                   string `json:"id"`
	OrderNo              string `json:"orderNo"`
	RequestID            string `json:"requestId"`
	QuoteID              string `json:"quoteId"`
	SupplierName         string `json:"supplierName"`
	TotalCents           int    `json:"totalCents"`
	ExpectedDeliveryDate string `json:"expectedDeliveryDate"`
	Status               string `json:"status"`
	CreatedAt            string `json:"createdAt"`
}

type StoreData struct {
	Requests []PurchaseRequest `json:"requests"`
	Quotes   []SupplierQuote   `json:"quotes"`
	Orders   []PurchaseOrder   `json:"orders"`
}

type App struct {
	mu       sync.Mutex
	dataPath string
	data     StoreData
}

func main() {
	app, err := NewApp(filepath.Join("data", "store.json"))
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/overview", app.handleOverview)
	mux.HandleFunc("/api/requests", app.handleRequests)
	mux.HandleFunc("/api/requests/", app.handleRequestActions)
	mux.Handle("/", staticFileServerWithCharset(http.Dir(filepath.Join("..", "frontend"))))

	log.Printf("procurement quote service listening on http://%s", listenAddr)
	if err := http.ListenAndServe(listenAddr, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

func NewApp(dataPath string) (*App, error) {
	app := &App{dataPath: dataPath}
	if err := os.MkdirAll(filepath.Dir(dataPath), 0755); err != nil {
		return nil, err
	}
	if err := app.load(); err != nil {
		return nil, err
	}
	return app, nil
}

func (a *App) load() error {
	raw, err := os.ReadFile(a.dataPath)
	if errors.Is(err, os.ErrNotExist) {
		a.data = seedData()
		return a.saveLocked()
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		a.data = seedData()
		return a.saveLocked()
	}
	return json.Unmarshal(raw, &a.data)
}

func (a *App) saveLocked() error {
	raw, err := json.MarshalIndent(a.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.dataPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, a.dataPath)
}

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, http.StatusOK, a.snapshotLocked())
}

func (a *App) handleRequests(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.mu.Lock()
		defer a.mu.Unlock()
		writeJSON(w, http.StatusOK, a.snapshotLocked())
	case http.MethodPost:
		var input PurchaseRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
		if err := validateRequest(input); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		input.ID = "req-" + randomID()
		input.Status = "quoting"
		input.CreatedAt = now
		input.UpdatedAt = now

		a.mu.Lock()
		a.data.Requests = append(a.data.Requests, input)
		err := a.saveLocked()
		result := a.snapshotLocked()
		a.mu.Unlock()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to persist request")
			return
		}
		writeJSON(w, http.StatusCreated, result)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleRequestActions(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/requests/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "route not found")
		return
	}
	requestID, action := parts[0], parts[1]
	switch action {
	case "quotes":
		a.createQuote(w, r, requestID)
	case "orders":
		a.createOrder(w, r, requestID)
	default:
		writeError(w, http.StatusNotFound, "route not found")
	}
}

func (a *App) createQuote(w http.ResponseWriter, r *http.Request, requestID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var input SupplierQuote
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := validateQuote(input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	input.ID = "quote-" + randomID()
	input.RequestID = requestID
	input.CreatedAt = now

	a.mu.Lock()
	if a.findRequestLocked(requestID) == nil {
		a.mu.Unlock()
		writeError(w, http.StatusNotFound, "request not found")
		return
	}
	a.data.Quotes = append(a.data.Quotes, input)
	err := a.saveLocked()
	result := a.snapshotLocked()
	a.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to persist quote")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (a *App) createOrder(w http.ResponseWriter, r *http.Request, requestID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var input struct {
		QuoteID string `json:"quoteId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(input.QuoteID) == "" {
		writeError(w, http.StatusBadRequest, "quoteId is required")
		return
	}

	a.mu.Lock()
	req := a.findRequestLocked(requestID)
	quote := a.findQuoteLocked(input.QuoteID)
	if req == nil {
		a.mu.Unlock()
		writeError(w, http.StatusNotFound, "request not found")
		return
	}
	if quote == nil || quote.RequestID != requestID {
		a.mu.Unlock()
		writeError(w, http.StatusNotFound, "quote not found for request")
		return
	}
	if existing := a.findOrderByRequestLocked(requestID); existing != nil {
		result := a.snapshotLocked()
		a.mu.Unlock()
		writeJSON(w, http.StatusOK, result)
		return
	}

	now := time.Now().UTC()
	total := quote.UnitPriceCents*req.Quantity + quote.FreightCents
	order := PurchaseOrder{
		ID:                   "po-" + randomID(),
		OrderNo:              fmt.Sprintf("PO-%s-%03d", now.Format("20060102"), len(a.data.Orders)+1),
		RequestID:            requestID,
		QuoteID:              quote.ID,
		SupplierName:         quote.SupplierName,
		TotalCents:           total,
		ExpectedDeliveryDate: now.AddDate(0, 0, quote.LeadDays).Format("2006-01-02"),
		Status:               "created",
		CreatedAt:            now.Format(time.RFC3339),
	}
	a.data.Orders = append(a.data.Orders, order)
	for i := range a.data.Requests {
		if a.data.Requests[i].ID == requestID {
			a.data.Requests[i].Status = "ordered"
			a.data.Requests[i].UpdatedAt = now.Format(time.RFC3339)
			break
		}
	}
	err := a.saveLocked()
	result := a.snapshotLocked()
	a.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to persist order")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (a *App) snapshotLocked() StoreData {
	result := StoreData{
		Requests: append([]PurchaseRequest(nil), a.data.Requests...),
		Quotes:   append([]SupplierQuote(nil), a.data.Quotes...),
		Orders:   append([]PurchaseOrder(nil), a.data.Orders...),
	}
	sort.Slice(result.Requests, func(i, j int) bool {
		return result.Requests[i].CreatedAt > result.Requests[j].CreatedAt
	})

	bestByRequest := map[string]string{}
	bestTotal := map[string]int{}
	quantityByRequest := map[string]int{}
	for _, req := range a.data.Requests {
		quantityByRequest[req.ID] = req.Quantity
	}

	quotesByRequest := map[string][]int{}
	for i, quote := range result.Quotes {
		quantity := quantityByRequest[quote.RequestID]
		total := quote.UnitPriceCents*quantity + quote.FreightCents
		result.Quotes[i].TotalCents = total
		result.Quotes[i].PaymentDays = parsePaymentDays(quote.PaymentTerms)
		if _, ok := bestTotal[quote.RequestID]; !ok || total < bestTotal[quote.RequestID] {
			bestTotal[quote.RequestID] = total
			bestByRequest[quote.RequestID] = quote.ID
		}
		quotesByRequest[quote.RequestID] = append(quotesByRequest[quote.RequestID], i)
	}

	for _, indices := range quotesByRequest {
		if len(indices) == 0 {
			continue
		}
		totals := make([]int, len(indices))
		leads := make([]int, len(indices))
		payments := make([]int, len(indices))
		for k, idx := range indices {
			totals[k] = result.Quotes[idx].TotalCents
			leads[k] = result.Quotes[idx].LeadDays
			payments[k] = result.Quotes[idx].PaymentDays
		}
		tMin, tMax := minMaxInt(totals)
		lMin, lMax := minMaxInt(leads)
		pMin, pMax := minMaxInt(payments)

		bestCompIdx := 0
		var bestCompScore float64 = -1
		for k, idx := range indices {
			ps := normalizeLowerBetter(totals[k], tMin, tMax)
			ls := normalizeLowerBetter(leads[k], lMin, lMax)
			pys := normalizeHigherBetter(payments[k], pMin, pMax)
			comp := ps*weightPrice + ls*weightLead + pys*weightPayment
			result.Quotes[idx].Score = ScoreBreakdown{
				PriceScore:   round2(ps),
				LeadScore:    round2(ls),
				PaymentScore: round2(pys),
				Composite:    round2(comp),
			}
			result.Quotes[idx].IsRecommended = bestByRequest[result.Quotes[idx].RequestID] == result.Quotes[idx].ID
			if comp > bestCompScore {
				bestCompScore = comp
				bestCompIdx = idx
			}
		}
		result.Quotes[bestCompIdx].IsBestComposite = true
	}

	sort.Slice(result.Quotes, func(i, j int) bool {
		if result.Quotes[i].RequestID == result.Quotes[j].RequestID {
			if result.Quotes[i].Score.Composite != result.Quotes[j].Score.Composite {
				return result.Quotes[i].Score.Composite > result.Quotes[j].Score.Composite
			}
			return result.Quotes[i].TotalCents < result.Quotes[j].TotalCents
		}
		return result.Quotes[i].CreatedAt > result.Quotes[j].CreatedAt
	})
	sort.Slice(result.Orders, func(i, j int) bool {
		return result.Orders[i].CreatedAt > result.Orders[j].CreatedAt
	})
	return result
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (a *App) findRequestLocked(id string) *PurchaseRequest {
	for i := range a.data.Requests {
		if a.data.Requests[i].ID == id {
			return &a.data.Requests[i]
		}
	}
	return nil
}

func (a *App) findQuoteLocked(id string) *SupplierQuote {
	for i := range a.data.Quotes {
		if a.data.Quotes[i].ID == id {
			return &a.data.Quotes[i]
		}
	}
	return nil
}

func (a *App) findOrderByRequestLocked(requestID string) *PurchaseOrder {
	for i := range a.data.Orders {
		if a.data.Orders[i].RequestID == requestID {
			return &a.data.Orders[i]
		}
	}
	return nil
}

func validateRequest(req PurchaseRequest) error {
	if strings.TrimSpace(req.ItemName) == "" {
		return errors.New("itemName is required")
	}
	if req.Quantity <= 0 {
		return errors.New("quantity must be greater than 0")
	}
	if strings.TrimSpace(req.Unit) == "" {
		return errors.New("unit is required")
	}
	if req.BudgetCents < 0 {
		return errors.New("budgetCents must be non-negative")
	}
	if strings.TrimSpace(req.RequiredDate) == "" {
		return errors.New("requiredDate is required")
	}
	if strings.TrimSpace(req.Requester) == "" {
		return errors.New("requester is required")
	}
	return nil
}

func validateQuote(quote SupplierQuote) error {
	if strings.TrimSpace(quote.SupplierName) == "" {
		return errors.New("supplierName is required")
	}
	if quote.UnitPriceCents <= 0 {
		return errors.New("unitPriceCents must be greater than 0")
	}
	if quote.FreightCents < 0 {
		return errors.New("freightCents must be non-negative")
	}
	if quote.LeadDays <= 0 {
		return errors.New("leadDays must be greater than 0")
	}
	if strings.TrimSpace(quote.PaymentTerms) == "" {
		return errors.New("paymentTerms is required")
	}
	if strings.TrimSpace(quote.ValidUntil) == "" {
		return errors.New("validUntil is required")
	}
	return nil
}

const (
	weightPrice   = 0.50
	weightLead    = 0.30
	weightPayment = 0.20
)

func parsePaymentDays(terms string) int {
	t := strings.ToLower(strings.TrimSpace(terms))
	if t == "" {
		return 0
	}
	if strings.Contains(t, "cod") || strings.Contains(t, "cash") {
		return 0
	}
	re := regexp.MustCompile(`(\d+)\s*%?\s*deposit`)
	if m := re.FindStringSubmatch(t); len(m) == 2 {
		if pct, err := strconv.Atoi(m[1]); err == nil {
			return -pct / 5
		}
	}
	re = regexp.MustCompile(`net\s*(\d+)`)
	if m := re.FindStringSubmatch(t); len(m) == 2 {
		if d, err := strconv.Atoi(m[1]); err == nil {
			return d
		}
	}
	re = regexp.MustCompile(`(\d+)\s*days?`)
	if m := re.FindStringSubmatch(t); len(m) == 2 {
		if d, err := strconv.Atoi(m[1]); err == nil {
			return d
		}
	}
	re = regexp.MustCompile(`^(\d+)$`)
	if m := re.FindStringSubmatch(t); len(m) == 2 {
		if d, err := strconv.Atoi(m[1]); err == nil {
			return d
		}
	}
	return 0
}

func minMaxInt(vals []int) (int, int) {
	mi, ma := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < mi {
			mi = v
		}
		if v > ma {
			ma = v
		}
	}
	return mi, ma
}

func normalizeLowerBetter(val, min, max int) float64 {
	if max == min {
		return 100
	}
	return 100 * float64(max-val) / float64(max-min)
}

func normalizeHigherBetter(val, min, max int) float64 {
	if max == min {
		return 100
	}
	return 100 * float64(val-min) / float64(max-min)
}

func seedData() StoreData {
	now := time.Now().UTC()
	req := PurchaseRequest{
		ID:           "req-seed-001",
		ItemName:     "Industrial Tablets",
		Quantity:     24,
		Unit:         "pcs",
		BudgetCents:  960000,
		RequiredDate: now.AddDate(0, 0, 25).Format("2006-01-02"),
		Requester:    "Ops Team",
		Note:         "Rugged tablets for warehouse receiving stations.",
		Status:       "quoting",
		CreatedAt:    now.Add(-2 * time.Hour).Format(time.RFC3339),
		UpdatedAt:    now.Add(-2 * time.Hour).Format(time.RFC3339),
	}
	return StoreData{
		Requests: []PurchaseRequest{req},
		Quotes: []SupplierQuote{
			{
				ID:             "quote-seed-001",
				RequestID:      req.ID,
				SupplierName:   "Northwind Supply",
				UnitPriceCents: 37200,
				FreightCents:   3500,
				LeadDays:       9,
				PaymentTerms:   "Net 30",
				ValidUntil:     now.AddDate(0, 0, 11).Format("2006-01-02"),
				Remark:         "Includes standard warranty.",
				CreatedAt:      now.Add(-90 * time.Minute).Format(time.RFC3339),
			},
			{
				ID:             "quote-seed-002",
				RequestID:      req.ID,
				SupplierName:   "Apex Devices",
				UnitPriceCents: 36500,
				FreightCents:   5200,
				LeadDays:       12,
				PaymentTerms:   "50% deposit",
				ValidUntil:     now.AddDate(0, 0, 13).Format("2006-01-02"),
				Remark:         "Lowest unit price but slower delivery.",
				CreatedAt:      now.Add(-80 * time.Minute).Format(time.RFC3339),
			},
		},
		Orders: []PurchaseOrder{},
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func staticFileServerWithCharset(root http.Dir) http.Handler {
	fs := http.FileServer(root)
	charsetExts := map[string]string{
		".html": "text/html; charset=utf-8",
		".css":  "text/css; charset=utf-8",
		".js":   "application/javascript; charset=utf-8",
		".json": "application/json; charset=utf-8",
		".svg":  "image/svg+xml; charset=utf-8",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ext := strings.ToLower(filepath.Ext(r.URL.Path))
		if ct, ok := charsetExts[ext]; ok {
			w.Header().Set("Content-Type", ct)
		}
		fs.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func randomID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}
