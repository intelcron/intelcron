package domain

import "fmt"

// ExportMaxRows caps the rows of one Observables export (docs/PRODUCT.md: Observable export), so one export does not
// use too much compute or memory in the browser. Rows are counted before anything is sent.
const ExportMaxRows = 100_000

// ExportTooLargeError refuses an export with more rows than ExportMaxRows.
type ExportTooLargeError struct{ Rows int }

func (e ExportTooLargeError) Error() string {
	return fmt.Sprintf("This export has %d rows; the limit is %d. Narrow the filters and try again.", e.Rows,
		ExportMaxRows)
}
