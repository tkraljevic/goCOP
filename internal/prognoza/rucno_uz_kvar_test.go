package prognoza

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Ručno očitanje iz sata koji je pripao mjernom uređaju: dok uređaj valja,
// vrijedi uređaj, a kad se izbaci, vrijedi ručno. Letve i brojevi su
// izmišljeni.

// uredjajIRucno su očitanja letve „proba”: uređaj svaki puni sat javlja
// 100 cm (osim u satima iz uredjaj), a mjeritelj je u 7:20 očitao 180 cm.
func uredjajIRucno(uredjaj map[int]int) []redakOcitanja {
	out := []redakOcitanja{{sat: 7, minuta: 20, cm: 180, izvor: models.ReadingSourceManual}}
	for h := range 13 {
		cm, zadan := uredjaj[h]
		if !zadan {
			cm = 100
		}
		out = append(out, redakOcitanja{sat: h, cm: cm, izvor: models.ReadingSourceImport})
	}
	return out
}

// provjeriSate uspoređuje vodostaje po satu; sat bez vodostaja u zeli ne
// smije biti u računu.
func provjeriSate(t *testing.T, sati map[int64]sirovoOcitanje, sat func(int) int64, zeli map[int]int64) {
	t.Helper()
	for h := range 13 {
		s, ima := sati[sat(h)]
		cm, treba := zeli[h]
		if ima != treba || s.cm.Int64 != cm {
			t.Errorf("sat %d h: %d cm, u računu %v; želim %d, %v", h, s.cm.Int64, ima, cm, treba)
		}
	}
}

// Uređaj od 7 h čeka drugo ručno očitanje, pod ručnom je oznakom ili u
// kvaru koji potvrđuje susjed: iz 7 h ostaje ručno, a ostali sati uređaja
// ne ulaze. Dok uređaj valja, i u 7 h vrijedi uređaj.
func TestRucnoOstajeKadSeUredjajIzbaci(t *testing.T) {
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, models.Zagreb)
	od, do := pocetak.Add(7*time.Hour), pocetak.Add(12*time.Hour)
	doSedam := map[int]int64{0: 100, 1: 100, 2: 100, 3: 100, 4: 100, 5: 100, 6: 100, 7: 180}
	for ime, postavi := range map[string]func(*Osvjezivac){
		"čeka drugo ručno": func(o *Osvjezivac) { o.CekanjeRucnog = cekaOd(od.Add(20*time.Minute), models.CekaDrugoRucno, nil) },
		"ručna oznaka": func(o *Osvjezivac) {
			o.Kvarovi = &kvaroviZadani{kvarovi: []plato.Kvar{{Od: od, Do: do, Traje: true, Oznaka: &plato.Oznaka{Od: od}}}}
		},
		"kvar uz potvrdu susjeda": func(o *Osvjezivac) {
			o.Kvarovi = &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Zaglavljen, Od: od, Do: do, Cm: 100, Traje: true,
				Susjed: &plato.Pomak{Letva: "gornja", Cm: 60}}}}
		},
	} {
		t.Run(ime, func(t *testing.T) {
			o, sat := letvaSRucnim(t, pocetak, uredjajIRucno(nil)...)
			postavi(o)
			ctx := sBiljeznikomKvarova(context.Background())
			sati, err := o.ucitajSirovo(ctx, "proba", pocetak)
			if err != nil {
				t.Fatal(err)
			}
			provjeriSate(t, sati, sat, doSedam)
			if !sati[sat(7)].rucno {
				t.Error("7 h nije ručno")
			}
			if kv := kvaroviIzdanja(ctx); len(kv) != 1 || !slices.Equal(kv[0].Rucni, []int64{sat(7)}) {
				t.Errorf("kvarovi %+v", kv)
			}
		})
	}
	t.Run("uređaj valja", func(t *testing.T) {
		o, sat := letvaSRucnim(t, pocetak, uredjajIRucno(nil)...)
		sati, err := o.ucitajSirovo(context.Background(), "proba", pocetak)
		if err != nil {
			t.Fatal(err)
		}
		if s := sati[sat(7)]; s.rucno || s.cm.Int64 != 100 || len(sati) != 13 {
			t.Errorf("7 h: %+v, sati %d", s, len(sati))
		}
	})
}

// Lažni skok uređaja u 7:00 (900 cm) ne smije odnijeti ručno iz 7:20, ni
// kad iza njega još nema očitanja koje bi ga potvrdilo.
func TestRucnoOstajeUzLazniSkok(t *testing.T) {
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, models.Zagreb)
	redci := uredjajIRucno(map[int]int{7: 900})
	for ime, r := range map[string][]redakOcitanja{
		"vratio se": redci,
		"zadnji":    slices.DeleteFunc(slices.Clone(redci), func(r redakOcitanja) bool { return r.sat > 7 }),
	} {
		o, sat := letvaSRucnim(t, pocetak, r...)
		ctx := sBiljeznikomSkokova(context.Background())
		sati, err := o.ucitajSirovo(ctx, "proba", pocetak)
		if err != nil {
			t.Fatal(err)
		}
		if s := sati[sat(7)]; !s.rucno || s.cm.Int64 != 180 {
			t.Errorf("%s: 7 h: %+v", ime, s)
		}
		if s := skokoviIzdanja(ctx); ime == "vratio se" && (len(s) != 1 || s[0].Cm != 900) {
			t.Errorf("%s: izbačeno %+v", ime, s)
		}
	}
}

// Ručno kojem je u račun smio samo izmjereni protok vrijedi kao u praznom
// satu kad se uređaj izbaci, a pouzdano ručno istog sata ima prednost.
func TestIstisnutiRucniProtok(t *testing.T) {
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, models.Zagreb)
	procjena := func(h int) redakOcitanja {
		return redakOcitanja{sat: h, minuta: 5, cm: 300, q: 77.0, izvor: models.ReadingSourceManual,
			vrsta: models.BiljeskaProcjena, metoda: models.FlowMethodADCP}
	}
	o, sat := letvaSRucnim(t, pocetak, append(uredjajIRucno(nil), procjena(7), procjena(9))...)
	o.CekanjeRucnog = cekaOd(pocetak.Add(7*time.Hour), models.CekaDrugoRucno, nil)
	sati, err := o.ucitajSirovo(context.Background(), "proba", pocetak)
	if err != nil {
		t.Fatal(err)
	}
	if s := sati[sat(7)]; s.cm.Int64 != 180 || s.q.Valid {
		t.Errorf("7 h: %+v; želim pouzdano ručno", s)
	}
	if s, ima := sati[sat(9)]; !ima || s.cm.Valid || s.q.Float64 != 77 {
		t.Errorf("9 h: %+v, %v; želim samo izmjereni protok", s, ima)
	}
}

// Sito o uređaju kaže isto što i prije: sat iz kojeg je izbačen izbačen je,
// i kad je u račun ušlo ručno iz istog sata.
func TestSitoIzbaciUredjajUzRucno(t *testing.T) {
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC) // kao u bazi čvora
	o, _ := letvaSRucnim(t, pocetak, uredjajIRucno(map[int]int{3: 900})...)
	s := NovoSito(o.Ocitanja, nil, nil).SCekanjemRucnog(cekaOd(pocetak.Add(7*time.Hour), models.CekaDrugoRucno, nil))
	var rs []models.Reading
	for _, r := range uredjajIRucno(map[int]int{3: 900}) {
		cm := r.cm.(int)
		rs = append(rs, models.Reading{MeasuredAt: pocetak.Add(time.Duration(r.sat)*time.Hour + time.Duration(r.minuta)*time.Minute),
			LevelCm: &cm, Source: r.izvor})
	}
	izBaze, err := s.Prosij(context.Background(), "proba", pocetak, pocetak.Add(13*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	zadana, err := s.ProsijOcitanja(context.Background(), "proba", rs)
	if err != nil {
		t.Fatal(err)
	}
	for ime, p := range map[string]Prosijano{"iz baze": izBaze, "zadana": zadana} {
		for h := range 13 {
			kad := pocetak.Add(time.Duration(h) * time.Hour)
			if want := h == 3 || h >= 7; p.Izbaceno(kad) != want || p.Rucni(kad) {
				t.Errorf("%s, %d h: izbačen %v, ručni %v; želim izbačen %v", ime, h, p.Izbaceno(kad), p.Rucni(kad), want)
			}
		}
	}
}

// Vrh lanca kojem uređaj čeka drugo ručno očitanje drži ručno od kojeg
// čeka, a ne vrijednost uređaja prije njega, i napomena to kaže.
func TestVrhLancaDrziRucno(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	zadnji := time.Now().UTC().Truncate(time.Hour)
	o := lanacTriLetve(t, zadnji)
	if _, err := o.Ocitanja.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('1', ?, 180, ?)`,
		zadnji.Add(-8*time.Hour+20*time.Minute), models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	o.CekanjeRucnog = func(_ context.Context, letva string) (models.CekanjeRucnog, error) {
		if letva != "gornja" {
			return models.CekanjeRucnog{}, nil
		}
		return models.CekanjeRucnog{Od: zadnji.Add(-8*time.Hour + 20*time.Minute), Stanje: models.CekaDrugoRucno}, nil
	}
	ishod, err := o.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ishod.Sada != zadnji.Unix()/3600 {
		t.Errorf("izdano za %d, a zadnje očitanje je %d", ishod.Sada, zadnji.Unix()/3600)
	}
	if !slices.ContainsFunc(ishod.Izdane, func(i Izdana) bool {
		return i.Letva == "gornja" && i.Ciljni == ishod.Sada && i.Vrijednost == 180
	}) {
		t.Error("vrh ne drži ručno očitanje")
	}
	if !slices.ContainsFunc(ishod.Upozorenja, func(u Upozorenje) bool {
		return strings.HasSuffix(u.Opis, "prognoza ne uzima vrijednosti uređaja, nego drži zadnje ručno očitanje")
	}) {
		t.Errorf("upozorenja %+v", ishod.Upozorenja)
	}
}

// Kroz kvar s dva ručna očitanja vrh drži prvo dok ne stigne drugo, a prije
// prvog vrijednost prije kvara. Bez vrijednosti prije kvara drži samo
// ručna, a ručno kojeg u nizu veličine nema (nema krivulje) preskoči.
func TestDrziKrozKvar(t *testing.T) {
	sat0 := satDB(10).Unix() / 3600
	iz := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	kvar := KvarMjerila{Letva: "gornja", Kvar: plato.Kvar{Od: satDB(10), Do: satDB(16), Traje: true}, Rucni: []int64{sat0 + 2, sat0 + 5}}
	for ime, s := range map[string]struct {
		niz         map[int64]float64
		zeli        []float64 // 10–16 h
		drzi, rucno bool
	}{
		"prije i dva ručna": {map[int64]float64{sat0 - 1: 50, sat0 + 2: 80, sat0 + 5: 90}, []float64{50, 50, 80, 80, 80, 90, 90}, true, true},
		"samo ručna":        {map[int64]float64{sat0 + 2: 80, sat0 + 5: 90}, []float64{80, 80, 80, 90, 90}, true, true},
		"ručna bez niza":    {map[int64]float64{sat0 - 1: 50}, []float64{50, 50, 50, 50, 50, 50, 50}, true, false},
		"prazno":            {nil, nil, false, false},
	} {
		k := kvar
		n := (&Osvjezivac{}).drziKrozKvar(context.Background(), iz, NoviNiz(s.niz), &k)
		if got := n.Iznosi[max(0, len(n.Iznosi)-len(s.zeli)):]; !slices.Equal(got, s.zeli) || k.Drzi != s.drzi || k.DrziRucno != s.rucno {
			t.Errorf("%s: %v, drži %v, ručno %v", ime, got, k.Drzi, k.DrziRucno)
		}
	}
}
