package models

import "testing"

func TestGaugeSummaryOcitanjeVodostajaObjekta(t *testing.T) {
	cm := func(v int) *int { return &v }
	dobro1 := &Reading{LevelCm: cm(100), Source: ReadingSourceManual}
	dobro2 := &Reading{LevelCm: cm(120), Source: ReadingSourceManual}
	lose := &Reading{LevelCm: cm(820), Source: ReadingSourceManual, VrstaBiljeske: BiljeskaNepouzdano}

	// Objekt s nepouzdanim najnovijim i dva pouzdana: vodostaj i trend idu iz pouzdanih
	g := GaugeSummary{StructureID: "cs1", Latest: lose, Previous: dobro2, IzvanStadija: lose,
		VodostajZaStadij: dobro2, PrethodniZaStadij: dobro1}
	if got := g.OcitanjeVodostaja(); got != dobro2 {
		t.Errorf("OcitanjeVodostaja: %+v, želim dobro2", got)
	}
	if tr := g.Trend(); tr == nil || *tr != 20 {
		t.Errorf("Trend: %v, želim +20", tr)
	}

	// Objekt bez pouzdanog očitanja: OcitanjeVodostaja je nil, Trend nil
	samoLose := GaugeSummary{StructureID: "cs1", Latest: lose, IzvanStadija: lose}
	if got := samoLose.OcitanjeVodostaja(); got != nil || samoLose.Trend() != nil {
		t.Errorf("samo nepouzdano: %+v, trend %v", got, samoLose.Trend())
	}

	// Objekt s nepouzdanim Latest bez postavljenog IzvanStadija
	bezOznake := GaugeSummary{StructureID: "cs1", Latest: lose}
	if got := bezOznake.OcitanjeVodostaja(); got != nil {
		t.Errorf("nepouzdano bez IzvanStadija: %+v, želim nil", got)
	}

	// Objekt s dobrim najnovijim i nepouzdanim prethodnim: trend preskače nepouzdano
	preskok := GaugeSummary{StructureID: "cs1", Latest: dobro2, Previous: lose,
		VodostajZaStadij: dobro2, PrethodniZaStadij: dobro1}
	if got := preskok.OcitanjeVodostaja(); got != dobro2 {
		t.Errorf("preskok OcitanjeVodostaja: %+v", got)
	}
	if tr := preskok.Trend(); tr == nil || *tr != 20 {
		t.Errorf("preskok Trend: %v, želim +20", tr)
	}

	// Letva ostaje na Latest / Previous
	letva := GaugeSummary{StationID: "st1", Latest: dobro2, Previous: dobro1}
	if letva.OcitanjeVodostaja() != dobro2 || letva.PrethodnoVodostaja() != dobro1 {
		t.Error("letva ne vraća Latest/Previous")
	}
}
