package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
)

// Protok iz naše krivulje, iz krivulje izvora i procjena ne smiju se
// prikazivati kao izmjereni — ni u pregledu očitanja (bez znaka „≈”), ni u
// alatu get_station, ni na karti, ni u izvješću.
func TestProtokIzKrivuljeNijeIzmjerenUPrikazu(t *testing.T) {
	kad := time.Date(2026, 3, 6, 7, 0, 0, 0, models.Zagreb)
	q := 120.0
	cm := 340
	slucajevi := []struct {
		ime      string
		rd       models.Reading
		izmjeren bool
		opis     string
	}{
		{
			ime: "naša krivulja",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaNaseKrivulje,
				Source: models.ReadingSourceAutomatic,
			},
			izmjeren: false,
			opis:     "iz krivulje goCOP-a, izvor nije dao protok",
		},
		{
			ime: "naša krivulja iz ispravljenog vodostaja",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaIspravljenogVodostaja + " (izvor dao 110)",
				Source: models.ReadingSourceAutomatic,
			},
			izmjeren: false,
			opis:     "iz krivulje goCOP-a, iz ispravljenog vodostaja",
		},
		{
			ime: "krivulja izvora",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowMethod: models.FlowMethodKrivulja, FlowNote: "",
				Source: models.ReadingSourceImport,
			},
			izmjeren: false,
			opis:     "iz krivulje",
		},
		{
			ime: "procjena",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowMethod: models.FlowMethodProcjena,
				Source:     models.ReadingSourceManual,
			},
			izmjeren: false,
			opis:     "procjena",
		},
		{
			ime: "neispravljeni uređaj",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowNote: models.BiljeskaNeispravljenogUredjaja,
				Source:   models.ReadingSourceAutomatic,
			},
			izmjeren: false,
			opis:     "kako ga je dao izvor, uz neispravljenu vrijednost uređaja",
		},
		{
			ime: "izmjeren ADCP",
			rd: models.Reading{
				MeasuredAt: kad, LevelCm: &cm, FlowM3s: &q,
				FlowMethod: models.FlowMethodADCP,
				Source:     models.ReadingSourceManual,
			},
			izmjeren: true,
		},
	}

	h := &ReadingsHandler{}
	s, st := posluziteljPovijesti(t, arhivaKrajnosti(t))
	ctx := context.Background()

	for _, c := range slucajevi {
		t.Run(c.ime, func(t *testing.T) {
			rd := c.rd
			p := h.protokLetve(ctx, models.GaugeSummary{StationID: uuid.NewString(), Latest: &rd})
			if p.Izmjeren != c.izmjeren || p.Q != "120" {
				t.Errorf("protokLetve = %+v, želim Izmjeren=%v", p, c.izmjeren)
			}
			// Čak i kad opisOcitanja dobije ProtokLetve s Izmjeren=true, očitanje
			// iz krivulje ili procjene mora nositi znak „≈”.
			opis := opisOcitanja(rd, ProtokLetve{Q: "120", Izmjeren: true})
			imaPriblizno := strings.Contains(opis, "≈ 120 m³/s")
			if imaPriblizno == c.izmjeren {
				t.Errorf("opisOcitanja = %q, želim ≈=%v", opis, !c.izmjeren)
			}
			kp := s.KrajnostiPomocnika().Protok(ctx, st, rd)
			if kp == nil || kp.Izmjeren != c.izmjeren {
				t.Errorf("KrajnostiPomocnika.Protok = %+v, želim Izmjeren=%v", kp, c.izmjeren)
			}
			if !c.izmjeren && kp != nil && kp.Opis != c.opis {
				t.Errorf("KrajnostiPomocnika.Protok Opis = %q, želim %q", kp.Opis, c.opis)
			}
		})
	}
}

func TestNaslovProtokaINatpisiBezLaznogIzmjerenog(t *testing.T) {
	q := 120.0
	nasa := models.Reading{FlowM3s: &q, FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaNaseKrivulje}
	izvor := models.Reading{FlowM3s: &q, FlowMethod: models.FlowMethodKrivulja}
	procjena := models.Reading{FlowM3s: &q, FlowMethod: models.FlowMethodProcjena}
	adcp := models.Reading{FlowM3s: &q, FlowMethod: models.FlowMethodADCP}

	if got := naslovProtoka([]models.Reading{nasa}); got != "Protok iz krivulje goCOP-a" {
		t.Errorf("naša krivulja: %q", got)
	}
	if got := naslovProtoka([]models.Reading{procjena}); got != "Procijenjeni protok" {
		t.Errorf("procjena: %q", got)
	}
	if got := naslovProtoka([]models.Reading{nasa, adcp}); got != "Protok" {
		t.Errorf("naša + mjereni: %q", got)
	}
	if got := naslovProtoka([]models.Reading{nasa, izvor}); got != "Protok" {
		t.Errorf("naša + izvor: %q", got)
	}
	if got := naslovProtoka([]models.Reading{{}}); got != "Izmjereni protok" {
		t.Errorf("bez protoka: %q", got)
	}
	if got := kratkoPodrijetlo(models.FlowMethodProcjena); got != "procjena" {
		t.Errorf("kratkoPodrijetlo(procjena) = %q", got)
	}

	// Karta (stationMapItem): protok iz naše ili tuđe krivulje nosi opis, a
	// izmjereni ostaje samo broj s jedinicom.
	if got := protokNaKarti(adcp); got != "120 m³/s" {
		t.Errorf("karta izmjeren = %q", got)
	}
	if got := protokNaKarti(nasa); got != "120 m³/s (iz krivulje goCOP-a, izvor nije dao protok)" {
		t.Errorf("karta naša krivulja = %q", got)
	}
	if got := protokNaKarti(izvor); got != "120 m³/s (iz krivulje)" {
		t.Errorf("karta krivulja izvora = %q", got)
	}

	// Provjera tipa ProtokOcitanja za pomocnik.
	var po pomocnik.ProtokOcitanja
	po.Opis = "iz krivulje"
	if po.Opis != "iz krivulje" {
		t.Fatal("ProtokOcitanja.Opis")
	}
}
