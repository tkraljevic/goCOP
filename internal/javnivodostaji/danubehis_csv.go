package javnivodostaji

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// CitajCSVProtokDanubeHIS čita protok iz Results.csv koji se preuzme s
// DanubeHIS-a (stupci „Station code”, „Time (UTC)”, Q): po satu (unix, UTC)
// protok u m³/s. Redak bez protoka se preskače; nečitljiv redak je greška,
// s brojem retka.
func CitajCSVProtokDanubeHIS(r io.Reader) (map[int64]float64, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err == nil && !zaglavljeDanubeHIS(sve) {
		err = fmt.Errorf("zaglavlje nije \"Station code\",\"Time (UTC)\",Q")
	}
	if err != nil {
		return nil, err
	}
	out := map[int64]float64{}
	for i, red := range sve[1:] {
		if len(red) < 3 || strings.TrimSpace(red[2]) == "" {
			continue
		}
		t, err1 := time.Parse("2006-01-02 15:04", strings.TrimSpace(red[1]))
		q, err2 := strconv.ParseFloat(strings.TrimSpace(red[2]), 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("redak %d: nečitljivo vrijeme ili protok", i+2)
		}
		out[t.Unix()] = q
	}
	return out, nil
}

// zaglavljeDanubeHIS: prvi redak je zaglavlje Results.csv
func zaglavljeDanubeHIS(sve [][]string) bool {
	return len(sve) > 0 && len(sve[0]) >= 3 && strings.TrimSpace(sve[0][1]) == "Time (UTC)" && strings.TrimSpace(sve[0][2]) == "Q"
}
