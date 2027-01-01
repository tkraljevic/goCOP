package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// TestVrijemePoNasemSatuService provjerava da poruka o neispravnom
// zalijepljenom očitanju i tekstovi prijave PIN-om uvijek pišu naše vrijeme
// (Europe/Zagreb), neovisno o zoni sata računala.
func TestVrijemePoNasemSatuService(t *testing.T) {
	staraZona := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = staraZona })

	// 22:30 UTC ljeti = 00:30 idućeg dana po našem vremenu (CEST, +02:00)
	trenutak := time.Date(2026, 7, 15, 22, 30, 0, 0, time.UTC)

	t.Run("UveziZalijepljena piše vrijeme neispravnog retka po našem satu", func(t *testing.T) {
		svc := &ReadingService{}
		perms := &models.UserPermissions{IsGlobalAdmin: true}
		st := &models.Station{Name: "Letva Proba"}
		// Očitanje bez vrijednosti i bez napomene pada u validate()
		_, err := svc.UveziZalijepljena(context.Background(), perms, st, []models.Reading{
			{StationID: "st-1", MeasuredAt: trenutak},
		})
		if err == nil {
			t.Fatal("očekivana greška provjere očitanja")
		}
		if !strings.Contains(err.Error(), "16.7.2026. 00:30") {
			t.Fatalf("poruka ne piše naše vrijeme (očekivano 16.7.2026. 00:30): %v", err)
		}
	})

	t.Run("kadTekst piše naše vrijeme i kad je sat računala u UTC", func(t *testing.T) {
		if got := kadTekst(trenutak); got != "16.07.2026. u 00:30" {
			t.Fatalf("kadTekst = %q, očekivano 16.07.2026. u 00:30", got)
		}
	})
}
