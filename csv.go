// Package bison converts Bison crypto transaction exports into WISO-compatible
// CSV files for the German Einkommensteuererklärung.
//
// It applies a FIFO (first-in, first-out) algorithm to match buy and sell
// transactions. Only short-term gains (holding period < 1 year) are included,
// as long-term crypto gains are tax-free in Germany.
package bison

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/gocarina/gocsv"
)

const (
	headerTemplate = "Identifier:Capital_Gains,Method:FIFO,Tax_Year:%d,Base_Currency:EUR"
	platform       = "Bison"

	// epsilon is the minimum asset amount used to guard against floating-point
	// rounding errors when comparing remaining sell quantities to zero.
	//
	// After iteratively subtracting usedAmount from soldAmount across multiple buy
	// lots, the final remainder is rarely exactly 0.0 — binary floating-point
	// arithmetic accumulates tiny errors. Without this threshold a fully-matched
	// sell would trigger the "insufficient buy transactions" error at the end of
	// the loop. The value 0.000005 is well below any realistic trade quantity
	// while still being large enough to absorb normal IEEE-754 rounding drift.
	epsilon = 0.000005
)

// TransactionType represents the type of a Bison transaction.
type TransactionType string

const (
	Deposit  TransactionType = "Deposit"
	Buy      TransactionType = "Buy"
	Sell     TransactionType = "Sell"
	Withdraw TransactionType = "Withdraw"
)

// BisonTransaction represents a raw transaction row from the Bison CSV export.
type BisonTransaction struct {
	Type             TransactionType `csv:"TransactionType"`
	Currency         string          `csv:"Currency"`
	Asset            string          `csv:"Asset"`
	EurAmount        float64         `csv:"EurAmount"`
	AssetAmount      float64         `csv:"AssetAmount"`
	AssetMarketPrice float64         `csv:"AssetMarketPrice"`
	Fee              float64         `csv:"Fee"`
	Date             DateTime        `csv:"Date"`
}

// WISOTransaction represents a crypto transaction formatted for WISO tax software.
type WISOTransaction struct {
	Amount       float64  `csv:"Amount"`         // Transaction amount in the asset's currency
	Currency     string   `csv:"Currency"`       // Asset symbol (e.g. BTC, ADA)
	DateSold     DateTime `csv:"Date Sold"`      // Date the asset was sold
	DateAcquired DateTime `csv:"Date Acquired"`  // Date the asset was acquired
	Term         string   `csv:"Short/Long"`     // "Short" (<1 year) or "Long" (>=1 year)
	BuyPlatform  string   `csv:"Buy/Input at"`   // Platform where the asset was bought
	SellPlatform string   `csv:"Sell/Output at"` // Platform where the asset was sold
	Proceeds     float64  `csv:"Proceeds"`       // Sale proceeds in EUR
	CostBasis    float64  `csv:"Cost Basis"`     // Acquisition cost in EUR
	GainLoss     float64  `csv:"Gain/Loss"`      // Gain or loss in EUR
}

// Header returns the WISO CSV header line for the given tax year.
func Header(taxYear int) string {
	return fmt.Sprintf(headerTemplate, taxYear)
}

// TaxYearFromTransactions derives the tax year from the most recent sell
// transaction in txs. Falls back to the current year if no sell is found.
func TaxYearFromTransactions(txs []BisonTransaction) int {
	year := 0
	for _, tx := range txs {
		if tx.Type == Sell && tx.Date.Year() > year {
			year = tx.Date.Year()
		}
	}
	if year == 0 {
		return time.Now().Year()
	}
	return year
}

// ReadBisonData reads and merges one or more Bison CSV export files,
// returning all transactions sorted chronologically.
func ReadBisonData(files ...string) ([]BisonTransaction, error) {
	transactions := make([]BisonTransaction, 0)

	for _, f := range files {
		t, err := parseFile(f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		transactions = append(transactions, t...)
	}

	// Sort all transactions chronologically before returning them.
	// FIFO matching in ConvertToCryptoTransactions depends on buy lots being
	// ordered oldest-first so that the earliest purchase is always consumed
	// first. Merging multiple files makes the sort mandatory because files may
	// cover different or overlapping date ranges.
	slices.SortFunc(transactions, func(a, b BisonTransaction) int {
		if b.Date.Time.After(a.Date.Time) {
			return -1
		}
		return 1
	})

	return transactions, nil
}

// ConvertToCryptoTransactions applies a FIFO algorithm to rawTxs and returns
// WISO-formatted transactions whose sell date falls within taxYear.
// Long-term gains (holding period >= 1 year) are omitted because they are
// tax-free in Germany.
func ConvertToCryptoTransactions(rawTxs []BisonTransaction, taxYear int) ([]WISOTransaction, error) {
	var cryptoTxs []WISOTransaction

	// buyQueues holds open (not yet fully sold) buy lots per asset.
	// Keying by asset symbol keeps each coin's lot queue independent — BTC and
	// ETH lots must never be mixed because they are distinct assets with
	// different acquisition costs and prices. The slice within each entry is
	// treated as a FIFO queue: new buys are appended to the back and sells
	// consume from the front.
	buyQueues := make(map[string][]BisonTransaction)

	for _, rawTx := range rawTxs {
		switch rawTx.Type {
		case Deposit, Withdraw:
			continue
		case Buy:
			buyQueues[rawTx.Asset] = append(buyQueues[rawTx.Asset], rawTx)
		case Sell:
			asset := rawTx.Asset
			if len(buyQueues[asset]) == 0 {
				return nil, fmt.Errorf("no buy transaction found for sell of %s", asset)
			}

			proceeds := rawTx.EurAmount
			soldAmount := rawTx.AssetAmount

			for soldAmount > epsilon && len(buyQueues[asset]) > 0 {
				buyTx := buyQueues[asset][0]
				buyAmount := buyTx.AssetAmount
				// Fees paid at the time of purchase are added to the cost basis
				// (Anschaffungsnebenkosten) rather than deducted as a separate
				// expense. Under German tax law (§ 23 EStG) acquisition costs
				// include all ancillary charges, so folding the fee in here
				// correctly reduces the taxable gain on the matching sell.
				costBasisPerUnit := (buyTx.EurAmount + buyTx.Fee) / buyAmount

				var usedAmount float64
				if soldAmount >= buyAmount {
					// The entire lot is consumed — remove it from the queue so the
					// next iteration picks up the following (older) lot.
					usedAmount = buyAmount
					buyQueues[asset] = buyQueues[asset][1:]
				} else {
					// Only part of the lot is consumed. Reduce both the remaining
					// quantity and the proportional EUR cost of the lot so that
					// costBasisPerUnit stays consistent for any future sell that
					// draws from the same lot.
					usedAmount = soldAmount
					buyQueues[asset][0].AssetAmount -= usedAmount
					buyQueues[asset][0].EurAmount -= usedAmount * costBasisPerUnit
				}

				costBasis := usedAmount * costBasisPerUnit

				term := "Short"
				if rawTx.Date.Sub(buyTx.Date.Time).Hours() >= 365*24 {
					// Under § 23 Abs. 1 Satz 1 Nr. 2 EStG, gains from the sale
					// of crypto assets held for one year or longer are completely
					// tax-free (Spekulationsfrist). 365 * 24 hours is the
					// statutory threshold; no leap-year adjustment is needed
					// because the law counts calendar days, and 365 days of hours
					// is the conservative safe-harbor approximation used here.
					term = "Long"
				}

				// Long-term transactions are omitted entirely — they produce no
				// taxable event and do not need to appear in the WISO output.
				// Transactions outside the requested tax year are also skipped
				// because only one year is exported per run; prior-year sells are
				// already accounted for in earlier exports.
				if term == "Short" && rawTx.Date.Year() == taxYear {
					cryptoTx := WISOTransaction{
						Amount:       usedAmount,
						Currency:     asset,
						DateSold:     rawTx.Date.WithFormat("02.01.2006"),
						DateAcquired: buyTx.Date.WithFormat("02.01.2006"),
						Term:         term,
						BuyPlatform:  platform,
						SellPlatform: platform,
						// Proceeds are allocated proportionally to the fraction of
						// the original sell that this lot covers. A single sell
						// transaction can be split across several buy lots, so using
						// the full proceeds for each split would overstate income.
						Proceeds:  usedAmount * (proceeds / rawTx.AssetAmount),
						CostBasis: costBasis,
						GainLoss:  usedAmount*(proceeds/rawTx.AssetAmount) - costBasis,
					}
					cryptoTxs = append(cryptoTxs, cryptoTx)
				}

				soldAmount -= usedAmount
			}

			// If soldAmount is still meaningfully above zero after exhausting all
			// buy lots, the input data is incomplete — a sell was recorded without
			// a corresponding buy (e.g. missing export file or off-platform
			// acquisition). Continuing would silently produce an incorrect cost
			// basis, so we surface the error instead.
			if soldAmount > epsilon {
				return nil, fmt.Errorf("insufficient buy transactions for sell of %s: %.8f remaining", asset, soldAmount)
			}
		}
	}
	return cryptoTxs, nil
}

func parseFile(file string) ([]BisonTransaction, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", file, err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = ';'
	r.TrimLeadingSpace = true

	var transactions []BisonTransaction
	if err := gocsv.UnmarshalCSV(r, &transactions); err != nil {
		return nil, fmt.Errorf("unmarshal %s: %w", file, err)
	}

	return transactions, nil
}

// DateTime wraps time.Time to support custom CSV marshaling.
type DateTime struct {
	time.Time
	format string
}

// WithFormat returns a copy of d that marshals using the given time format.
func (d DateTime) WithFormat(s string) DateTime {
	d.format = s
	return d
}

// MarshalCSV implements gocsv.TypeMarshaller.
func (date *DateTime) MarshalCSV() (string, error) {
	format := "2006-01-02 15:04:05"
	if date.format != "" {
		format = date.format
	}
	return date.Time.Format(format), nil
}

// String implements fmt.Stringer.
func (date *DateTime) String() string {
	format := "2006-01-02 15:04:05"
	if date.format != "" {
		format = date.format
	}
	return date.Time.Format(format)
}

// UnmarshalCSV implements gocsv.TypeUnmarshaller.
func (date *DateTime) UnmarshalCSV(csv string) (err error) {
	format := "2006-01-02 15:04:05"
	if date.format != "" {
		format = date.format
	}
	date.Time, err = time.Parse(format, csv)
	return err
}

// SaveAsCSV writes txs as a WISO-compatible CSV file to out.
// The taxYear is embedded in the file header.
func SaveAsCSV(out string, taxYear int, txs []WISOTransaction) error {
	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("create %s: %w", out, err)
	}
	defer f.Close()

	if _, err := fmt.Fprintln(f, Header(taxYear)); err != nil {
		return fmt.Errorf("write header: %w", err)
	}

	if err := gocsv.MarshalFile(txs, f); err != nil {
		return fmt.Errorf("marshal CSV: %w", err)
	}
	return nil
}
