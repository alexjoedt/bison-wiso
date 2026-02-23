package bison

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── helpers ──────────────────────────────────────────────────────────────────

// mustParseDate parses a "2006-01-02 15:04:05" timestamp and panics on failure.
func mustParseDate(s string) DateTime {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		panic(err)
	}
	return DateTime{Time: t}
}

// approxEqual reports whether a and b differ by less than the given tolerance.
func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

// writeTempCSV writes content to a temp file and returns its path.
// The caller is responsible for removing the file via t.Cleanup.
func writeTempCSV(t *testing.T, content string) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "bison-*.csv")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	f.Close()
	return f.Name()
}

// bisonCSV builds a minimal Bison CSV from a header + rows (semicolon-separated).
const bisonCSVHeader = "TransactionType; Currency; Asset; EurAmount; AssetAmount; AssetMarketPrice; Fee; Date\n"

// ── DateTime ─────────────────────────────────────────────────────────────────

func TestDateTime_UnmarshalCSV_DefaultFormat(t *testing.T) {
	var d DateTime
	if err := d.UnmarshalCSV("2024-03-15 10:30:00"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2024, 3, 15, 10, 30, 0, 0, time.UTC)
	if !d.Time.Equal(want) {
		t.Errorf("got %v, want %v", d.Time, want)
	}
}

func TestDateTime_UnmarshalCSV_InvalidValue(t *testing.T) {
	var d DateTime
	if err := d.UnmarshalCSV("not-a-date"); err == nil {
		t.Error("expected error for invalid date, got nil")
	}
}

func TestDateTime_MarshalCSV_DefaultFormat(t *testing.T) {
	d := mustParseDate("2024-03-15 10:30:00")
	s, err := d.MarshalCSV()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s != "2024-03-15 10:30:00" {
		t.Errorf("got %q, want %q", s, "2024-03-15 10:30:00")
	}
}

func TestDateTime_WithFormat_RoundTrip(t *testing.T) {
	d := mustParseDate("2024-03-15 10:30:00")
	formatted := d.WithFormat("02.01.2006")

	s, err := formatted.MarshalCSV()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if s != "15.03.2024" {
		t.Errorf("MarshalCSV got %q, want %q", s, "15.03.2024")
	}
	if formatted.String() != "15.03.2024" {
		t.Errorf("String got %q, want %q", formatted.String(), "15.03.2024")
	}
}

func TestDateTime_String_DefaultFormat(t *testing.T) {
	d := mustParseDate("2024-03-15 10:30:00")
	if got := d.String(); got != "2024-03-15 10:30:00" {
		t.Errorf("got %q, want %q", got, "2024-03-15 10:30:00")
	}
}

// ── Header ───────────────────────────────────────────────────────────────────

func TestHeader(t *testing.T) {
	tests := []struct {
		year int
		want string
	}{
		{2024, "Identifier:Capital_Gains,Method:FIFO,Tax_Year:2024,Base_Currency:EUR"},
		{2023, "Identifier:Capital_Gains,Method:FIFO,Tax_Year:2023,Base_Currency:EUR"},
	}
	for _, tc := range tests {
		if got := Header(tc.year); got != tc.want {
			t.Errorf("Header(%d) = %q, want %q", tc.year, got, tc.want)
		}
	}
}

// ── TaxYearFromTransactions ───────────────────────────────────────────────────

func TestTaxYearFromTransactions_Empty(t *testing.T) {
	year := TaxYearFromTransactions(nil)
	if year != time.Now().Year() {
		t.Errorf("empty slice: got %d, want %d", year, time.Now().Year())
	}
}

func TestTaxYearFromTransactions_NoBuysOnly(t *testing.T) {
	txs := []BisonTransaction{
		{Type: Buy, Asset: "Ada", Date: mustParseDate("2023-05-01 00:00:00")},
	}
	year := TaxYearFromTransactions(txs)
	if year != time.Now().Year() {
		t.Errorf("no sells: got %d, want current year %d", year, time.Now().Year())
	}
}

func TestTaxYearFromTransactions_SingleSell(t *testing.T) {
	txs := []BisonTransaction{
		{Type: Sell, Asset: "Ada", Date: mustParseDate("2024-06-10 00:00:00")},
	}
	if got := TaxYearFromTransactions(txs); got != 2024 {
		t.Errorf("got %d, want 2024", got)
	}
}

func TestTaxYearFromTransactions_MultipleYears(t *testing.T) {
	txs := []BisonTransaction{
		{Type: Sell, Asset: "Ada", Date: mustParseDate("2023-06-10 00:00:00")},
		{Type: Sell, Asset: "Btc", Date: mustParseDate("2024-12-20 00:00:00")},
		{Type: Sell, Asset: "Eth", Date: mustParseDate("2022-01-01 00:00:00")},
	}
	if got := TaxYearFromTransactions(txs); got != 2024 {
		t.Errorf("got %d, want 2024", got)
	}
}

// ── ReadBisonData ─────────────────────────────────────────────────────────────

func TestReadBisonData_FileNotFound(t *testing.T) {
	_, err := ReadBisonData("/nonexistent/path/file.csv")
	if err == nil {
		t.Error("expected error for missing file, got nil")
	}
}

func TestReadBisonData_SingleFile(t *testing.T) {
	content := bisonCSVHeader +
		"Deposit; Eur; ; 100.00; ; ; 0; 2024-01-01 00:00:00\n" +
		"Buy; Eur; Ada; 50.00; 100.0; 0.5; 0; 2024-01-02 00:00:00\n"

	path := writeTempCSV(t, content)
	txs, err := ReadBisonData(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 2 {
		t.Errorf("got %d transactions, want 2", len(txs))
	}
}

func TestReadBisonData_MultipleFilesMergedAndSorted(t *testing.T) {
	// File 1: later date
	file1 := writeTempCSV(t, bisonCSVHeader+
		"Buy; Eur; Ada; 25.00; 50.0; 0.5; 0; 2024-03-01 00:00:00\n")
	// File 2: earlier date
	file2 := writeTempCSV(t, bisonCSVHeader+
		"Buy; Eur; Ada; 50.00; 100.0; 0.5; 0; 2024-01-01 00:00:00\n")

	txs, err := ReadBisonData(file1, file2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 2 {
		t.Fatalf("got %d transactions, want 2", len(txs))
	}
	// Should be sorted oldest first.
	if !txs[0].Date.Before(txs[1].Date.Time) {
		t.Errorf("transactions not sorted: first=%v, second=%v", txs[0].Date, txs[1].Date)
	}
}

func TestReadBisonData_InvalidCSV(t *testing.T) {
	path := writeTempCSV(t, "not;valid;csv;data\ngarbage\n")
	_, err := ReadBisonData(path)
	if err == nil {
		t.Error("expected error for invalid CSV, got nil")
	}
}

// ── ConvertToCryptoTransactions ───────────────────────────────────────────────

// buildTx is a convenience constructor for BisonTransaction test fixtures.
func buildTx(typ TransactionType, asset string, eur, amount float64, date string) BisonTransaction {
	return BisonTransaction{
		Type:        typ,
		Currency:    "Eur",
		Asset:       asset,
		EurAmount:   eur,
		AssetAmount: amount,
		Fee:         0,
		Date:        mustParseDate(date),
	}
}

func TestConvert_EmptyInput(t *testing.T) {
	txs, err := ConvertToCryptoTransactions(nil, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("got %d transactions, want 0", len(txs))
	}
}

func TestConvert_BuyOnly_NoOutput(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 100.0, "2024-01-01 00:00:00"),
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("got %d transactions, want 0", len(txs))
	}
}

func TestConvert_DepositWithdrawSkipped(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Deposit, "", 100.0, 0, "2024-01-01 00:00:00"),
		buildTx(Withdraw, "", 50.0, 0, "2024-06-01 00:00:00"),
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("got %d transactions, want 0", len(txs))
	}
}

func TestConvert_ShortTermGain(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 100.0, "2024-01-01 00:00:00"),  // €0.50/unit
		buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00"), // €0.80/unit
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 1 {
		t.Fatalf("got %d transactions, want 1", len(txs))
	}

	tx := txs[0]
	if tx.Currency != "Ada" {
		t.Errorf("Currency = %q, want Ada", tx.Currency)
	}
	if tx.Term != "Short" {
		t.Errorf("Term = %q, want Short", tx.Term)
	}
	if tx.Amount != 100.0 {
		t.Errorf("Amount = %f, want 100.0", tx.Amount)
	}
	if tx.Proceeds != 80.0 {
		t.Errorf("Proceeds = %f, want 80.0", tx.Proceeds)
	}
	if tx.CostBasis != 50.0 {
		t.Errorf("CostBasis = %f, want 50.0", tx.CostBasis)
	}
	const wantGain = 30.0 // 80 - 50
	if tx.GainLoss != wantGain {
		t.Errorf("GainLoss = %f, want %f", tx.GainLoss, wantGain)
	}
}

func TestConvert_LongTermExcluded(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 100.0, "2023-01-01 00:00:00"),  // bought >1 year before sell
		buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00"), // long-term
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("long-term: got %d transactions, want 0", len(txs))
	}
}

func TestConvert_SellInWrongTaxYear_Excluded(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 100.0, "2023-01-01 00:00:00"),
		buildTx(Sell, "Ada", 80.0, 100.0, "2023-06-01 00:00:00"), // sell in 2023, not 2024
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 0 {
		t.Errorf("wrong year: got %d transactions, want 0", len(txs))
	}
}

func TestConvert_SellWithNoBuy_Error(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00"),
	}
	_, err := ConvertToCryptoTransactions(raw, 2024)
	if err == nil {
		t.Error("expected error for sell without prior buy, got nil")
	}
}

func TestConvert_PartialSell_FIFO(t *testing.T) {
	// Buy 200 units; sell only 60. FIFO: 60 units consumed from first lot.
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 100.0, 200.0, "2024-01-01 00:00:00"), // €0.50/unit
		buildTx(Sell, "Ada", 36.0, 60.0, "2024-06-01 00:00:00"),  // €0.60/unit
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 1 {
		t.Fatalf("got %d transactions, want 1", len(txs))
	}

	tx := txs[0]
	if tx.Amount != 60.0 {
		t.Errorf("Amount = %f, want 60.0", tx.Amount)
	}
	// Cost basis: 60 * (100/200) = 30.0
	if tx.CostBasis != 30.0 {
		t.Errorf("CostBasis = %f, want 30.0", tx.CostBasis)
	}
}

func TestConvert_SellSpansMultipleBuyLots(t *testing.T) {
	// Three buy lots of 50 units each; sell 120 units (consumes lot1 fully,
	// lot2 fully, and 20 units from lot3).
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 50.0, "2024-01-01 00:00:00"),  // €1.00/unit
		buildTx(Buy, "Ada", 100.0, 50.0, "2024-02-01 00:00:00"), // €2.00/unit
		buildTx(Buy, "Ada", 75.0, 50.0, "2024-03-01 00:00:00"),  // €1.50/unit
		buildTx(Sell, "Ada", 180.0, 120.0, "2024-09-01 00:00:00"),
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Expect 3 WISO rows (one per buy lot consumed).
	if len(txs) != 3 {
		t.Fatalf("got %d transactions, want 3", len(txs))
	}
	amounts := []float64{txs[0].Amount, txs[1].Amount, txs[2].Amount}
	want := []float64{50.0, 50.0, 20.0}
	for i := range want {
		if amounts[i] != want[i] {
			t.Errorf("txs[%d].Amount = %f, want %f", i, amounts[i], want[i])
		}
	}
}

func TestConvert_MultipleAssets_IndependentQueues(t *testing.T) {
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 100.0, "2024-01-01 00:00:00"),
		buildTx(Buy, "Btc", 500.0, 0.01, "2024-01-01 00:00:00"),
		buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00"),
		buildTx(Sell, "Btc", 600.0, 0.01, "2024-06-01 00:00:00"),
	}
	txs, err := ConvertToCryptoTransactions(raw, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 2 {
		t.Fatalf("got %d transactions, want 2", len(txs))
	}
	currencies := map[string]bool{txs[0].Currency: true, txs[1].Currency: true}
	if !currencies["Ada"] || !currencies["Btc"] {
		t.Errorf("expected Ada and Btc, got %v", currencies)
	}
}

func TestConvert_InsufficientBuy_Error(t *testing.T) {
	// Only 50 units available but trying to sell 100.
	raw := []BisonTransaction{
		buildTx(Buy, "Ada", 50.0, 50.0, "2024-01-01 00:00:00"),
		buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00"),
	}
	_, err := ConvertToCryptoTransactions(raw, 2024)
	if err == nil {
		t.Error("expected error for insufficient buy inventory, got nil")
	}
}

func TestConvert_FeeIncludedInCostBasis(t *testing.T) {
	buy := BisonTransaction{
		Type:        Buy,
		Currency:    "Eur",
		Asset:       "Ada",
		EurAmount:   50.0,
		AssetAmount: 100.0,
		Fee:         5.0, // €5 fee
		Date:        mustParseDate("2024-01-01 00:00:00"),
	}
	sell := buildTx(Sell, "Ada", 80.0, 100.0, "2024-06-01 00:00:00")

	txs, err := ConvertToCryptoTransactions([]BisonTransaction{buy, sell}, 2024)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(txs) != 1 {
		t.Fatalf("got %d transactions, want 1", len(txs))
	}
	// Cost basis = (50 + 5) / 100 * 100 = 55.0
	if !approxEqual(txs[0].CostBasis, 55.0, 1e-9) {
		t.Errorf("CostBasis = %.10f, want ~55.0 (fee included)", txs[0].CostBasis)
	}
}

// ── SaveAsCSV ─────────────────────────────────────────────────────────────────

func TestSaveAsCSV_WritesHeaderAndRows(t *testing.T) {
	txs := []WISOTransaction{
		{
			Amount:       100.0,
			Currency:     "Ada",
			DateSold:     mustParseDate("2024-06-01 00:00:00").WithFormat("02.01.2006"),
			DateAcquired: mustParseDate("2024-01-01 00:00:00").WithFormat("02.01.2006"),
			Term:         "Short",
			BuyPlatform:  "Bison",
			SellPlatform: "Bison",
			Proceeds:     80.0,
			CostBasis:    50.0,
			GainLoss:     30.0,
		},
	}

	out := filepath.Join(t.TempDir(), "out.csv")
	if err := SaveAsCSV(out, 2024, txs); err != nil {
		t.Fatalf("SaveAsCSV: %v", err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "Tax_Year:2024") {
		t.Errorf("header not found in output:\n%s", content)
	}
	if !strings.Contains(content, "Ada") {
		t.Errorf("currency Ada not found in output:\n%s", content)
	}
}

func TestSaveAsCSV_EmptyTransactions(t *testing.T) {
	out := filepath.Join(t.TempDir(), "empty.csv")
	if err := SaveAsCSV(out, 2024, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if !strings.Contains(string(data), "Tax_Year:2024") {
		t.Errorf("expected header in empty output")
	}
}

func TestSaveAsCSV_InvalidPath(t *testing.T) {
	err := SaveAsCSV("/nonexistent/dir/out.csv", 2024, nil)
	if err == nil {
		t.Error("expected error for invalid output path, got nil")
	}
}

// ── Integration ───────────────────────────────────────────────────────────────

// TestIntegration_RoundTrip writes a minimal Bison CSV, converts it, and
// checks the resulting WISO output for correctness end-to-end.
func TestIntegration_RoundTrip(t *testing.T) {
	content := bisonCSVHeader +
		"Deposit; Eur; ; 200.00; ; ; 0; 2024-01-01 00:00:00\n" +
		"Buy; Eur; Ada; 100.00; 200.0; 0.5; 0; 2024-02-01 00:00:00\n" +
		"Sell; Eur; Ada; 160.00; 200.0; 0.8; 0; 2024-09-01 00:00:00\n"

	path := writeTempCSV(t, content)

	rawTxs, err := ReadBisonData(path)
	if err != nil {
		t.Fatalf("ReadBisonData: %v", err)
	}

	year := TaxYearFromTransactions(rawTxs)
	if year != 2024 {
		t.Errorf("TaxYear = %d, want 2024", year)
	}

	wisoTxs, err := ConvertToCryptoTransactions(rawTxs, year)
	if err != nil {
		t.Fatalf("ConvertToCryptoTransactions: %v", err)
	}
	if len(wisoTxs) != 1 {
		t.Fatalf("got %d WISO transactions, want 1", len(wisoTxs))
	}

	out := filepath.Join(t.TempDir(), "result.csv")
	if err := SaveAsCSV(out, year, wisoTxs); err != nil {
		t.Fatalf("SaveAsCSV: %v", err)
	}

	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "Tax_Year:2024") {
		t.Error("output missing tax year header")
	}
}
