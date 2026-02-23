package main

import (
	"fmt"
	"log"
	"os"

	bison "github.com/alexjoedt/bison-tax"
	"github.com/spf13/pflag"
)

func main() {
	var (
		files  []string
		output string
		year   int
	)

	pflag.StringArrayVarP(&files, "files", "f", []string{}, "Bison CSV export files to process")
	pflag.StringVarP(&output, "output", "o", "out.csv", "output CSV file path")
	pflag.IntVarP(&year, "year", "y", 0, "tax year (default: derived from the latest sell in the data)")
	pflag.Parse()

	if len(files) == 0 {
		pflag.Usage()
		os.Exit(1)
	}

	rawTxs, err := bison.ReadBisonData(files...)
	if err != nil {
		log.Fatal(err)
	}

	if year == 0 {
		year = bison.TaxYearFromTransactions(rawTxs)
	}

	cryptoTxs, err := bison.ConvertToCryptoTransactions(rawTxs, year)
	if err != nil {
		log.Fatal(err)
	}

	if err := bison.SaveAsCSV(output, year, cryptoTxs); err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Tax year: %d\n", year)
	fmt.Printf("Transactions written to: %s\n\n", output)

	fmt.Printf("| %-4s | %-12s | %-10s | %-10s | %-6s | %-10s | %-10s | %-10s |\n",
		"#", "Amount", "Date Sold", "Acquired", "Term", "Proceeds", "Cost", "Gain/Loss")
	fmt.Println("|------|--------------|------------|------------|--------|------------|------------|------------|")

	for i, tx := range cryptoTxs {
		amountStr := fmt.Sprintf("%.8f %s", tx.Amount, tx.Currency)
		fmt.Printf("| %-4d | %-12s | %-10s | %-10s | %-6s | %-10.2f | %-10.2f | %-10.2f |\n",
			i+1,
			amountStr,
			tx.DateSold.String(),
			tx.DateAcquired.String(),
			tx.Term,
			tx.Proceeds,
			tx.CostBasis,
			tx.GainLoss)
	}
}
