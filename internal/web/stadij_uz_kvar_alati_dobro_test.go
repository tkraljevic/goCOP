package web

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/service"
)

// Alati pomoćnika uz kvar mjernog uređaja kad je prag iz zadnjeg dobrog
// očitanja ili se ne zna. Letve i brojevi su izmišljeni.

// lukaUAlatima je Primjerska Luka u get_latest_readings (popis), u istom
// alatu s threshold "regular" (izvan poretka ili u njemu) i u get_station.
type lukaUAlatima struct {
	popis  pomocnik.ZadnjeJa
	izvan  *pomocnik.IzvanPoretkaJa
	poredu *pomocnik.ZadnjeJa
	letva  pomocnik.LetvaJa
	bez    int // letve bez praga, izvan poretka
}

func (p *postavaStadija) lukaUAlatima(t *testing.T, kv *kvaroviZadani) lukaUAlatima {
	t.Helper()
	iz := p.izvoriAlata(p.prov)
	iz.Kvarovi = kv
	var out lukaUAlatima
	var svi, prag pomocnik.OdgovorZadnjih
	zoviAlat(t, iz, "get_latest_readings", `{}`, &svi)
	zoviAlat(t, iz, "get_latest_readings", `{"threshold":"regular"}`, &prag)
	zoviAlat(t, iz, "get_station", `{"station":"`+p.luka.Code+`"}`, &out.letva)
	for _, z := range svi.Stations {
		if z.Code == p.luka.Code {
			out.popis = z
		}
	}
	for i, z := range prag.Stations {
		if z.Code == p.luka.Code {
			out.poredu = &prag.Stations[i]
		}
	}
	for i, z := range prag.OutsideOrder {
		if z.Code == p.luka.Code {
			out.izvan = &prag.OutsideOrder[i]
		}
	}
	out.bez = prag.WithoutThreshold
	return out
}

// pragIz provjerava da je prag s u stanju status iz očitanja od kad i cm.
func pragIz(t *testing.T, gdje string, s pomocnik.StadijUzKvarJa, status string, kad time.Time, cm int) {
	t.Helper()
	if s.ThresholdStatus != status || s.ThresholdFrom == nil || !s.ThresholdFrom.Equal(kad) || s.ThresholdFromCm == nil || *s.ThresholdFromCm != cm {
		t.Errorf("%s: %+v; treba %s od %v, %d cm", gdje, s, status, kad, cm)
	}
}

// U B je prag u alatima, kao stadij na zaslonu, viši od dvaju: operater je
// upisao 398 cm, a uređaj zatim javlja 120 cm. Uz prag stoje vrijeme i
// vodostaj očitanja iz kojeg je. Letva je izvan poretka prema pragu, ali se
// i ondje vidi na kojem je pragu. Novo ručno očitanje to odmah razriješi.
func TestAlatiUBPragIzZadnjegDobrog(t *testing.T) {
	const redovna = "prag redovne obrane"
	for ime, postavi := range map[string]func(p *postavaStadija, kv *kvaroviZadani) string{
		"čeka ručno": func(p *postavaStadija, kv *kvaroviZadani) string {
			p.cekaRucno(kv)
			return service.RazlogCekanjaRucnog
		},
		"prepoznat kvar": func(p *postavaStadija, kv *kvaroviZadani) string {
			kv.stanje = p.zaglavljena()
			return service.RazlogVjerojatnogKvara
		},
	} {
		t.Run(ime, func(t *testing.T) {
			kv := &kvaroviZadani{}
			p := novaPostavaStadija(t, kv)
			p.spustena(t)
			razlog, dobro := postavi(p, kv), p.sat.Add(-3*time.Hour)
			v := p.lukaUAlatima(t, kv)
			pragIz(t, "get_latest_readings", v.popis.StadijUzKvarJa, pomocnik.PragNepotvrden, dobro, 398)
			if v.popis.Threshold != redovna || v.popis.ThresholdNote != razlog || *v.popis.LevelCm != 120 {
				t.Errorf("get_latest_readings: %+v", v.popis)
			}
			vs := v.letva.VsThresholds
			pragIz(t, "get_station", vs.StadijUzKvarJa, pomocnik.PragNepotvrden, dobro, 398)
			if vs.Reached != redovna || vs.ThresholdNote != razlog || *vs.LevelCm != 398 || v.letva.Latest == nil || v.letva.Latest.LevelCm == nil || *v.letva.Latest.LevelCm != 120 {
				t.Errorf("get_station: %+v, latest %+v", vs, v.letva.Latest)
			}
			if v.izvan == nil || v.poredu != nil || v.izvan.Threshold != redovna || v.izvan.Reason != razlog || v.izvan.ThresholdNote != "" {
				t.Fatalf("izvan poretka: %+v, u poretku: %+v", v.izvan, v.poredu)
			}
			pragIz(t, "outside_order", v.izvan.StadijUzKvarJa, pomocnik.PragNepotvrden, dobro, 398)

			if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{p.rucnoU(p.sad.Add(-10*time.Minute), 130)}); err != nil {
				t.Fatal(err)
			}
			if v := p.lukaUAlatima(t, kv); v.popis.Threshold != "" || v.popis.ThresholdStatus != "" || v.letva.VsThresholds.ThresholdStatus != "" {
				t.Errorf("poslije ručnog 130 cm: %+v, %+v", v.popis, v.letva.VsThresholds)
			}
		})
	}
}

// Kad se u B zadnje dobro ne da pročitati, a uređaj je ispod praga, prag se
// ne zna: „nije provjereno”, a ne „ispod prvog praga”. Kad je i uređaj iznad
// praga, prag ostaje iz njega.
func TestAlatiUBDobroSeNeDaProcitati(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	kv.stanje = p.zaglavljena()
	p.prov.UzPopise(p.oznake.PoLetvama, dobraBezOcitanja{iznad: map[string]bool{p.luka.ID.String(): true}})
	if v := p.alati(t, p.prov); v.letva != "prag izvanredne obrane|not_confirmed|"+service.RazlogVjerojatnogKvara || v.zadnje != v.letva {
		t.Errorf("uređaj iznad praga: get_latest_readings %q, get_station %q", v.zadnje, v.letva)
	}
	p.spustena(t)
	want := "|not_checked|" + service.RazlogVjerojatnogKvara + " · nije provjereno"
	if v := p.alati(t, p.prov); v.zadnje != want || v.letva != want {
		t.Errorf("get_latest_readings %q, get_station %q; treba %q", v.zadnje, v.letva, want)
	}
}

// Uređaj je u kvaru koji je označio operater, a dobrog očitanja nema: alati
// ne daju ni vodostaj ni protok uređaja, kao ni zaslon. Letva s threshold
// ide izvan poretka zbog kvara, a ne među letve bez praga.
func TestAlatiBezDobrogBezVodostaja(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	q := 55.0
	uredjaj := p.uredjajU(p.sat.Add(-time.Hour), 412)
	uredjaj.FlowM3s = &q
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-2*time.Hour), 400), uredjaj})
	bez := p.lukaUAlatima(t, kv).bez
	p.oznaciOd(t, p.sat.Add(-6*time.Hour))
	v := p.lukaUAlatima(t, kv)
	if z := v.popis; z.ThresholdStatus != pomocnik.PragNepoznat || z.LevelCm != nil || z.ChangeCm != nil || z.FlowM3s != nil || z.FlowHow != "" {
		t.Errorf("get_latest_readings: %+v", z)
	}
	if v.letva.Latest != nil || v.letva.VsThresholds.ThresholdStatus != pomocnik.PragNepoznat || v.letva.VsThresholds.LevelCm != nil {
		t.Errorf("get_station: %+v, %+v", v.letva.Latest, v.letva.VsThresholds)
	}
	if v.izvan == nil || v.izvan.Reason != service.RazlogKvaraOperatera || v.izvan.Threshold != "" || v.poredu != nil || v.bez != bez {
		t.Errorf("izvan poretka %+v, u poretku %+v, bez praga %d (prije %d)", v.izvan, v.poredu, v.bez, bez)
	}
}

// „Provjera ne radi” govori o današnjem stanju: get_readings ga piše uz
// očitanja zadnjih 14 dana, a uz starija samo prag, kao stranica letve.
func TestAlatiProvjeraNeRadiStaraOcitanja(t *testing.T) {
	kv := &kvaroviZadani{greska: errors.New("baza je zaključana")}
	p := novaPostavaStadija(t, kv)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-20*24*time.Hour), 412), p.uredjajU(p.sat.Add(-time.Hour), 412)})
	var o pomocnik.OdgovorOcitanja
	zoviAlat(t, p.izvoriAlata(p.prov), "get_readings", `{"station":"`+p.luka.Code+`","days":30}`, &o)
	if len(o.Readings) != 2 {
		t.Fatalf("očitanja: %+v", o.Readings)
	}
	novo, staro := o.Readings[0], o.Readings[1]
	if novo.ThresholdStatus != pomocnik.PragNeprovjeren || novo.ThresholdNote != service.RazlogProvjeraNeRadi {
		t.Errorf("novo: %+v", novo)
	}
	if staro.Threshold != "prag izvanredne obrane" || staro.ThresholdStatus != "" || staro.ThresholdNote != "" {
		t.Errorf("staro: %+v", staro)
	}
}

// Kad je zadnje dobro očitanje ručno, provjereno je i dok provjera kvara ne
// radi: ni jedan alat uz prag iz njega ne piše „nije provjereno”, kao ni
// zaslon.
func TestAlatiUARucnoDobroJeProvjereno(t *testing.T) {
	kv := &kvaroviZadani{greska: errors.New("baza je zaključana")}
	p := novaPostavaStadija(t, kv)
	p.zamijeniOcitanja(t, []models.Reading{p.rucnoU(p.sat.Add(-3*time.Hour), 398), p.uredjajU(p.sat.Add(-time.Hour), 412)})
	p.oznaciOd(t, p.sat.Add(-2*time.Hour))
	want := "prag redovne obrane|from_last_good|" + service.RazlogKvaraOperatera
	if v := p.alati(t, p.prov); v.zadnje != want || v.letva != want {
		t.Errorf("get_latest_readings %q, get_station %q; treba %q", v.zadnje, v.letva, want)
	}
	if v := p.prikaz(t); strings.Contains(v.popis, "nije provjereno") {
		t.Errorf("popis %q", v.popis)
	}
}

// Ručno očitanje ostaje u poretku prema pragu i kad je mjerni uređaj u
// kvaru: vodostaj je upisao operater, a ne uređaj.
func TestAlatiRucnoOcitanjeUPoretkuUzKvar(t *testing.T) {
	for ime, oznaci := range map[string]bool{"prepoznat kvar": false, "oznaka operatera": true} {
		t.Run(ime, func(t *testing.T) {
			kv := &kvaroviZadani{}
			p := novaPostavaStadija(t, kv)
			k := p.zaglavljena()[p.luka.Code]
			if oznaci {
				p.oznaci(t)
				k.Oznaka = &plato.Oznaka{}
			}
			kv.stanje = map[string]*plato.Kvar{p.luka.Code: k}
			p.rucno(t) // 405 cm
			v := p.lukaUAlatima(t, kv)
			if v.izvan != nil || v.poredu == nil || *v.poredu.LevelCm != 405 || v.poredu.VsThreshold == nil || !v.poredu.VsThreshold.Reached {
				t.Errorf("izvan poretka: %+v, u poretku: %+v", v.izvan, v.poredu)
			}
		})
	}
}
