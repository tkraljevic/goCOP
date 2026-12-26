package service

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Slučajevi iz pregleda od 23. 12. 2026. za izvješće u 07:00 i list dnevnika
// istog dana. Letva Ravnica i svi brojevi su izmišljeni.
func TestDokumentiUzKvarIzPregleda(t *testing.T) {
	sedam := uSat(7, 0)
	pet30 := uSat(5, 30)
	sest := uSat(6, 0)
	kvar := func(od, do time.Time) *probnaMjerila { return &probnaMjerila{kvarovi: []plato.Kvar{{Od: od, Do: do}}} }
	sOznakom := func(m MjerilaKvara, od time.Time, do *time.Time) KvarLetve {
		return kvarLetveIz(m, oznakaOd(od, do), nil)
	}
	nepouzdano := rucno(820, uSat(8, 30))
	nepouzdano.VrstaBiljeske = models.BiljeskaNepouzdano
	ispravljeno := uredjaja(560, sedam)
	sirovo := 400
	ispravljeno.SirovoCm = &sirovo
	b := "nije potvrđeno: " + RazlogVjerojatnogKvara
	cekaB := "nije potvrđeno: " + RazlogCekanjaRucnog

	for _, s := range []struct {
		ime string
		k   KvarLetve
		rds []models.Reading
		// izvješće: vrijednost, sat i napomena; list: redak
		vrijednost, sat, napomena, list string
	}{
		// 3: kvar koji je prestao i kvar ispred oznake
		{"3: uređaj je stajao noću i proradio", kvarLetveIz(kvar(uSat(1, 0), uSat(4, 0)), nil, nil),
			[]models.Reading{uredjaja(412, uSat(3, 0)), uredjaja(456, sedam)}, "+456", "07:00", "", "Ravna - Ravnica: 456 cm"},
		{"3: izvješće za sat unutar prestalog kvara", kvarLetveIz(kvar(uSat(5, 0), uSat(7, 0)), nil, nil),
			[]models.Reading{uredjaja(412, sedam), uredjaja(456, uSat(10, 0))}, "", "07:00", b, "Ravna - Ravnica: 456 cm"},
		{"3: dva kvara istog dana, izvješće pada u prvi", kvarLetveIz(&probnaMjerila{kvarovi: []plato.Kvar{{Od: uSat(6, 0), Do: uSat(8, 0)}, {Od: uSat(15, 0), Do: uSat(17, 0)}}}, nil, nil),
			[]models.Reading{uredjaja(412, sedam), uredjaja(456, uSat(12, 0))}, "", "07:00", b, "Ravna - Ravnica: 456 cm"},
		{"3: oznaka kasnije od početka kvara", sOznakom(kvar(uSat(4, 0), uSat(23, 0)), uSat(6, 0), nil),
			[]models.Reading{uredjaja(412, uSat(5, 0)), uredjaja(412, sedam)}, "", "07:00", RazlogKvaraOperatera, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		// 4: letva još nije naučena
		{"4: nenaučena letva", kvarLetveIz(&probnaMjerila{err: plato.ErrNijeNauceno}, nil, nil),
			[]models.Reading{uredjaja(412, sedam)}, "+412", "07:00", "nije provjereno: " + RazlogProvjeraNeRadi, "Ravna - Ravnica: 412 cm (nije provjereno)"},
		// 5: u B se ne uzima ranije očitanje
		{"5: B ne uzima ranije očitanje", kvarLetveIz(kvar(sest, uSat(23, 0)), nil, nil),
			[]models.Reading{uredjaja(400, uSat(5, 0)), uredjaja(900, sedam)}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		// 6: oznaka pokriva trenutak dokumenta, a očitanja nema
		{"6: oznaka od jučer, danas ništa", sOznakom(nil, danKvara.Add(-5*time.Hour), nil),
			[]models.Reading{uredjaja(390, danKvara.Add(-6*time.Hour))}, "", "07:00", RazlogKvaraOperatera, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		{"6: oznaka bez ijednog očitanja", sOznakom(nil, danKvara.Add(-5*time.Hour), nil),
			nil, "", "07:00", RazlogKvaraOperatera, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		{"6: jučer dobro, danas pod oznakom", sOznakom(nil, uSat(1, 0), nil),
			[]models.Reading{uredjaja(390, danKvara.Add(-6*time.Hour)), uredjaja(412, sedam)}, "", "07:00", RazlogKvaraOperatera, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		// 7: izuzeta letva čeka ručno očitanje
		{"7: izuzeta letva čeka ručno", kvarLetveIz(&probnaMjerila{izuzeta: true}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: sest}}),
			[]models.Reading{uredjaja(412, sedam)}, "", "07:00", cekaB, "Ravna - Ravnica: — (" + cekaB + ")"},
		// 8: prepoznat kvar i oznaka po punom satu, čekanje po minuti
		{"8: 06:50 u kvaru od 07:00", kvarLetveIz(kvar(sedam, uSat(23, 0)), nil, nil),
			[]models.Reading{uredjaja(1185, uSat(6, 50))}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		{"8: 06:30 je već sat 07:00", kvarLetveIz(kvar(sedam, uSat(23, 0)), nil, nil),
			[]models.Reading{uredjaja(1185, uSat(6, 30))}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		{"8: 06:29 je još sat 06:00", kvarLetveIz(kvar(sedam, uSat(8, 0)), nil, nil),
			[]models.Reading{uredjaja(405, uSat(6, 29))}, "+405", "06:29", "", "Ravna - Ravnica: 405 cm"},
		{"8: 07:10 pod oznakom samo za 07:00", sOznakom(nil, sedam, &sedam),
			[]models.Reading{uredjaja(1185, uSat(7, 10))}, "", "07:00", RazlogKvaraOperatera, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		// oznaka pokriva 07:00, pa napomena ostaje; kraj dana nije pod njom
		{"8: 07:30 poslije oznake do 07:00", sOznakom(nil, sedam, &sedam),
			[]models.Reading{uredjaja(405, uSat(7, 30))}, "+405", "07:30", RazlogKvaraOperatera, "Ravna - Ravnica: 405 cm"},
		{"8: kraj prestalog kvara je uključiv", kvarLetveIz(kvar(uSat(5, 0), sedam), nil, nil),
			[]models.Reading{uredjaja(412, uSat(7, 20))}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		// čekanje od 06:50 pokriva i 07:00 i kraj dana
		{"8: čekanje pokriva trenutak dokumenta", kvarLetveIz(&probnaMjerila{}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: uSat(6, 50)}}),
			[]models.Reading{uredjaja(405, uSat(6, 40))}, "", "07:00", cekaB, "Ravna - Ravnica: — (" + cekaB + ")"},
		// 9: ručno ima prednost u A, B i C
		{"9: C, ručno pola sata prije", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil),
			[]models.Reading{uredjaja(412, sedam), rucno(405, uSat(6, 30))}, "+405", "06:30", "", ""},
		{"9: C, ručno u isti sat", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil),
			[]models.Reading{rucno(405, sedam), uredjaja(412, sedam)}, "+405", "07:00", "", "Ravna - Ravnica: 405 cm"},
		{"9: C, uređaj i ručno u isti sat, drugim redom", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil),
			[]models.Reading{uredjaja(412, sedam), rucno(405, sedam)}, "+405", "07:00", "", "Ravna - Ravnica: 405 cm"},
		{"9: A od 06:45, ručno u 08:00", sOznakom(nil, uSat(6, 45), nil),
			[]models.Reading{uredjaja(400, uSat(6, 30)), rucno(405, uSat(8, 0))}, "+405", "08:00", "", "Ravna - Ravnica: 405 cm"},
		{"9: B, ručno nepouzdano ne ulazi", kvarLetveIz(kvar(sest, uSat(23, 0)), nil, nil),
			[]models.Reading{uredjaja(412, sedam), nepouzdano}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		// 12: kvar ima prednost pred greškom druge provjere
		{"12: prepoznat kvar uz grešku čekanja", kvarLetveIz(kvar(sest, uSat(23, 0)), nil, probnoCekanje{err: errors.New("baza")}),
			[]models.Reading{uredjaja(412, sedam)}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
		{"12: čekanje uz grešku prepoznavanja", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: sest}}),
			[]models.Reading{uredjaja(412, sedam)}, "", "07:00", cekaB, "Ravna - Ravnica: — (" + cekaB + ")"},
		// 14: bez napomene uz dobar broj uređaja koji opet radi
		{"14: zatvorena oznaka", sOznakom(nil, uSat(3, 0), &pet30),
			[]models.Reading{uredjaja(405, sedam), uredjaja(410, uSat(20, 0))}, "+405", "07:00", "", "Ravna - Ravnica: 410 cm"},
		// 20: stari zapis s prevelikim ispravkom je B
		{"20: prevelik ispravak", kvarLetveIz(&probnaMjerila{}, nil, nil),
			[]models.Reading{ispravljeno}, "", "07:00", b, "Ravna - Ravnica: — (" + b + ")"},
	} {
		// izvješće dobije samo očitanja od 05:00 do 09:00, kao u vodostajiU7
		var oko7 []models.Reading
		for _, o := range s.rds {
			if !o.MeasuredAt.Before(uSat(5, 0)) && !o.MeasuredAt.After(uSat(9, 0)) {
				oko7 = append(oko7, o)
			}
		}
		v := models.VodostajUIzvjescu{Sat: "07:00"}
		vodostajU7(&v, oko7, sedam, s.k)
		if v.Vrijednost != s.vrijednost || v.Sat != s.sat || v.Napomena != s.napomena {
			t.Errorf("%s, izvješće: %q u %s, napomena %q", s.ime, v.Vrijednost, v.Sat, v.Napomena)
		}
		if s.list == "" {
			continue
		}
		got := ""
		if r := vodostajLetve(ravnica, s.rds, danKvara, danKvara.AddDate(0, 0, 1), s.k); len(r) == 1 {
			got = r[0]
		}
		if got != s.list {
			t.Errorf("%s, list: %q, očekivano %q", s.ime, got, s.list)
		}
	}
}

// Čekanje ručnog očitanja gleda se po minuti, a ne po punom satu: 06:40 je
// prije čekanja od 06:50, iako je najbliži puni sat 07:00.
func TestCekanjeRucnogPoMinuti(t *testing.T) {
	k := kvarLetveIz(&probnaMjerila{}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: uSat(6, 50)}})
	if s := k.Za(uredjaja(405, uSat(6, 40))); s.Slucaj != BezKvara {
		t.Errorf("06:40: %+v", s)
	}
	if s := k.Za(uredjaja(405, uSat(6, 50))); s.Slucaj != KvarNepotvrden || s.Razlog != RazlogCekanjaRucnog {
		t.Errorf("06:50: %+v", s)
	}
	if s := k.UTrenutku(uSat(6, 49)); s.Slucaj != BezKvara {
		t.Errorf("trenutak 06:49: %+v", s)
	}
}

// Zadano očitanje akta: u B i uz čekanje ručnog nijedno; u A samo dobro
// očitanje od dana akta, a starije se nudi bez odabira.
func TestZadanoOcitanjeAkta(t *testing.T) {
	sada := uSat(12, 0)
	b := StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogVjerojatnogKvara}
	cekanje := StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogCekanjaRucnog}
	a := StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
	danas := OcitanjeZaAkt{Reading: uredjaja(405, uSat(8, 0))}
	jucer := OcitanjeZaAkt{Reading: uredjaja(398, danKvara.Add(-2*time.Hour))}
	for _, s := range []struct {
		ime        string
		izbor      []OcitanjeZaAkt
		ispod      bool
		trenutak   StanjeOcitanja
		zadano     int
		bezZadanog StanjeOcitanja
	}{
		{"bez kvara", []OcitanjeZaAkt{danas, jucer}, false, StanjeOcitanja{}, 0, StanjeOcitanja{}},
		{"bez kvara, od jučer", []OcitanjeZaAkt{jucer}, false, StanjeOcitanja{}, 0, StanjeOcitanja{}},
		{"B", []OcitanjeZaAkt{{Reading: uredjaja(900, uSat(11, 0)), Stanje: b}, danas}, false, StanjeOcitanja{}, -1, b},
		{"čeka ručno", []OcitanjeZaAkt{danas}, false, cekanje, -1, cekanje},
		{"čeka ručno, zadnje je ručno od danas", []OcitanjeZaAkt{{Reading: rucno(398, uSat(9, 0))}, danas}, false, cekanje, 0, StanjeOcitanja{}},
		{"čeka ručno, bez očitanja", nil, false, cekanje, -1, cekanje},
		{"A, dobro od danas", []OcitanjeZaAkt{danas}, true, StanjeOcitanja{}, 0, StanjeOcitanja{}},
		{"A, dobro od jučer", []OcitanjeZaAkt{jucer}, true, StanjeOcitanja{}, -1, a},
		{"A u trenutku akta, od jučer", []OcitanjeZaAkt{jucer}, false, a, -1, a},
		{"A bez dobrog", nil, true, StanjeOcitanja{}, -1, a},
		{"bez očitanja", nil, false, StanjeOcitanja{}, -1, StanjeOcitanja{}},
	} {
		if z, bez := zadanoOcitanje(s.izbor, s.ispod, s.trenutak, sada); z != s.zadano || bez != s.bezZadanog {
			t.Errorf("%s: %d %+v, očekivano %d %+v", s.ime, z, bez, s.zadano, s.bezZadanog)
		}
	}
}
