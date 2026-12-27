package crm

import "testing"

// BenchmarkSearchBusinessCustomers measures a search over 1,000 customers, with
// the cards of the same page.
func BenchmarkSearchBusinessCustomers(b *testing.B) {
	service, businessID := setupSummaryPerfDB(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := service.GetBusinessCustomers(businessID, 1, 20, "555 01", ""); err != nil {
			b.Fatal(err)
		}
		if _, err := service.GetBusinessCustomerSummary(businessID, "555 01", "", ""); err != nil {
			b.Fatal(err)
		}
	}
}
