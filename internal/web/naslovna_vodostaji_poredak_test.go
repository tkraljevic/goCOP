package web

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kartica Vodostaji sektora: prvo letve na dionicama sektora i objekti
// sektora, zatim letve koje sektor samo prati. Unutar skupine poredak ostaje,
// a letva iznad praga i dalje ide na vrh, i kad je sektor samo prati.
func TestVodostajiSektoraPrvoDionice(t *testing.T) {
	sad := time.Now()
	letva := func(naziv string, dionice, sektori []string, faza models.DefensePhase) models.GaugeSummary {
		return models.GaugeSummary{Name: naziv, StationID: naziv, SektoriDionica: dionice, SectorIDs: sektori, Phase: faza,
			Latest: &models.Reading{LevelCm: cmNaslovne(100), MeasuredAt: sad}}
	}
	letve := []models.GaugeSummary{
		letva("Baja", nil, []string{"P"}, models.PhaseNormal),
		letva("Belišće", []string{"P"}, []string{"P"}, models.PhaseNormal),
		letva("Bratislava", nil, []string{"P"}, models.PhasePrep),
		letva("Daleko", []string{"Q"}, []string{"Q"}, models.PhaseNormal),
		letva("Draž", []string{"P"}, []string{"P", "Q"}, models.PhaseNormal),
		{Name: "Ustava", StructureID: "u", SectorID: "P", SectorIDs: []string{"P"}},
	}
	var nazivi []string
	for _, g := range letveSektora(letve, "P") {
		nazivi = append(nazivi, g.Name)
	}
	if want := []string{"Belišće", "Draž", "Ustava", "Baja", "Bratislava"}; !slices.Equal(nazivi, want) {
		t.Errorf("letve sektora: %v; očekivano %v", nazivi, want)
	}
	nazivi = nil
	for _, r := range vodostajiSektora(letve, func(models.GaugeSummary) *int { return nil }, "P", sad).Redovi {
		nazivi = append(nazivi, r.Glavno)
	}
	if want := []string{"Bratislava", "Belišće", "Draž", "Baja"}; !slices.Equal(nazivi, want) {
		t.Errorf("kartica Vodostaji: %v; očekivano %v", nazivi, want)
	}
}
