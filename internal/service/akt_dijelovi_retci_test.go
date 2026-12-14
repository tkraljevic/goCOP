package service

import (
	"context"
	"slices"
	"testing"

	"gocop/internal/models"
)

// Dio bez vode, raspona i opsega piše izvorni opis iz Privitka, a dio bez
// ičega izostaje; dionica s više dijelova i tada ima crticu
func TestRetciDijelovaBezPodataka(t *testing.T) {
	s := &AktService{}
	sec := models.Section{Code: "P.9.1", Parts: []models.SectionPart{
		{Seq: 1, Description: "nasip uz izmišljeno selo"},
		{Seq: 2},
		{Seq: 3, WatercourseName: "kanal Probnik (Probno)", Bank: "L"},
	}}
	got := s.retciDijelova(context.Background(), sec, []int{1, 2, 3})
	if ocek := []string{"– nasip uz izmišljeno selo", "– l.o. kanal Probnik"}; !slices.Equal(got, ocek) {
		t.Errorf("retci: %q, očekivano %q", got, ocek)
	}
	if opis, err := s.opisDionice(context.Background(), nil, models.Section{Code: "P.9.2", Description: " opis dionice ", Parts: []models.SectionPart{{Seq: 1}}}, nil, false); err != nil || opis != "opis dionice" {
		t.Errorf("dionica s praznim dijelom: %q (%v)", opis, err)
	}
}
