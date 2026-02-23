# bison-tax

A small CLI tool and Go library that converts [Bison](https://bisonapp.com) crypto transaction exports into a WISO-compatible CSV file for the German *Einkommensteuererklärung*.

- Applies **FIFO** (first-in, first-out) cost basis accounting
- Includes only **short-term gains** (holding period < 1 year) — long-term gains from crypto are tax-free in Germany
- Filters output to the **target tax year** (auto-detected from the data or set via flag)
- Outputs a CSV with the header format expected by WISO Steuer

## Requirements

- Go 1.23 or later

## Installation

```sh
go install github.com/alexjoedt/bison-tax/cmd/bison-tax@latest
```

Or clone and build locally:

```sh
git clone https://github.com/alexjoedt/bison-tax.git
cd bison-tax
go build -o bison-tax ./cmd
```

## Usage

```
bison-tax -f export.csv [-o out.csv] [-y 2024]
```

| Flag | Short | Default | Description |
|---|---|---|---|
| `--files` | `-f` | — | Bison CSV export file(s) to process (repeatable) |
| `--output` | `-o` | `out.csv` | Output CSV file path |
| `--year` | `-y` | auto | Tax year; derived from the latest sell in the data if omitted |

### Example

```sh
# Single year
bison-tax -f TransactionExport-2024.csv -o wiso-2024.csv

# Multiple files (e.g. to carry forward FIFO lots from a prior year)
bison-tax -f TransactionExport-2023.csv -f TransactionExport-2024.csv -o wiso-2024.csv
```

The tool prints a summary table to stdout and writes the WISO CSV to the output file.

## Input format

Export your transactions from the Bison app: **Portfolio → Transaction history → Export**.

The CSV uses `;` as a separator and must contain these columns:

```
TransactionType; Currency; Asset; EurAmount; AssetAmount; AssetMarketPrice; Fee; Date
```

Supported transaction types: `Buy`, `Sell`, `Deposit`, `Withdraw`.

## Output format

The output file starts with a WISO header line followed by a standard CSV:

```
Identifier:Capital_Gains,Method:FIFO,Tax_Year:2024,Base_Currency:EUR
Amount,Currency,Date Sold,Date Acquired,Short/Long,Buy/Input at,Sell/Output at,Proceeds,Cost Basis,Gain/Loss
...
```

This file can be imported directly into WISO Steuer under *Kryptowährungen*.

## Library usage

```go
import bison "github.com/alexjoedt/bison-tax"

rawTxs, err := bison.ReadBisonData("export.csv")
if err != nil { ... }

year := bison.TaxYearFromTransactions(rawTxs) // or pass your own year

wiso, err := bison.ConvertToCryptoTransactions(rawTxs, year)
if err != nil { ... }

if err := bison.SaveAsCSV("out.csv", year, wiso); err != nil { ... }
```

## License

MIT — see [LICENSE](LICENSE).

