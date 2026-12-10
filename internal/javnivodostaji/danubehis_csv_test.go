package javnivodostaji

import (
	"strings"
	"testing"
	"time"
)

// Brojevi su izmišljeni.
func TestCitajCSVProtokDanubeHIS(t *testing.T) {
	csv := "\"Station code\",\"Time (UTC)\",Q\n\"X1\",\"2026-03-02 07:00\",1001.2\n\"X1\",\"2026-03-02 08:00\",\n"
	q, err := CitajCSVProtokDanubeHIS(strings.NewReader(csv))
	if err != nil || len(q) != 1 || q[time.Date(2026, 3, 2, 7, 0, 0, 0, time.UTC).Unix()] != 1001.2 {
		t.Fatalf("%v %v", q, err)
	}
	for _, krivo := range []string{"a,b,c\n", "\"Station code\",\"Time (UTC)\",Q\nX1,jučer,5\n", "\"Station code\",\"Time (UTC)\",Q\nX1,\"2026-03-02 07:00\",puno\n", ""} {
		if _, err := CitajCSVProtokDanubeHIS(strings.NewReader(krivo)); err == nil {
			t.Errorf("prošlo: %q", krivo)
		}
	}
}
