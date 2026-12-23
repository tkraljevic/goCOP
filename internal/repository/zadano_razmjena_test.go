package repository

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/obracun"
)

// Svako računalo pri prvom pokretanju, prije nego što uđe u mrežu, samo
// upiše zadani katalog sredstava, blagdane i koeficijente. Ovi testovi drže
// da time ne vrati ono što je u mreži promijenjeno ili obrisano.

// pokreni je pokretanje programa: površina iz knjige, pa zadani popisi
func pokreni(t *testing.T, racunala ...*cvor) {
	t.Helper()
	for _, c := range racunala {
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		nuzno(t, NewObracunRepository(c.db, c.rec).Osiguraj(ctxRaz))
		nuzno(t, NewMtsRepository(c.db, c.rec).OsigurajKatalog(ctxRaz))
	}
}

// posaljiNovo šalje ono što b po svojoj granici još nema, kao jedan smjer
// razmjene
func posaljiNovo(t *testing.T, a, b *cvor) {
	t.Helper()
	granica, err := b.rec.Frontier(ctxRaz)
	nuzno(t, err)
	delta, err := a.rec.Delta(ctxRaz, granica, nil, 0)
	nuzno(t, err)
	primi(t, b, delta)
}

// zadano je što na računalu stoji u tri popisa
type zadano struct {
	Vrste        map[string]models.VrstaSredstva
	Blagdani     map[string]obracun.Pravilo
	Koeficijenti obracun.Koeficijenti
}

func procitajZadano(t *testing.T, c *cvor) zadano {
	t.Helper()
	z := zadano{Vrste: map[string]models.VrstaSredstva{}, Blagdani: map[string]obracun.Pravilo{}}
	vrste, err := NewMtsRepository(c.db, c.rec).ListVrste(ctxRaz, true)
	nuzno(t, err)
	for _, v := range vrste {
		v.UpdatedAt = time.Time{}
		z.Vrste[v.ID] = v
	}
	o := NewObracunRepository(c.db, c.rec)
	blagdani, err := o.Blagdani(ctxRaz)
	nuzno(t, err)
	for _, b := range blagdani {
		z.Blagdani[b.ID] = b
	}
	z.Koeficijenti, err = o.Koeficijenti(ctxRaz)
	nuzno(t, err)
	return z
}

const probniKoeficijent = 9.99

// promijeniZadano je ono što administrator promijeni: jednoj vrsti naziv,
// drugu ugasi, treću obriše, promijeni koeficijent i makne blagdan
func promijeniZadano(t *testing.T, c *cvor) {
	t.Helper()
	m, o := NewMtsRepository(c.db, c.rec), NewObracunRepository(c.db, c.rec)
	vrsta := func(id string) *models.VrstaSredstva {
		v, err := m.GetVrsta(ctxRaz, id)
		nuzno(t, err)
		if v == nil {
			t.Fatalf("na računalu %s nema zadane vrste %s", c.ime, id)
		}
		return v
	}
	v := vrsta("dalekozor")
	v.Naziv = "Dalekozor 10x50"
	nuzno(t, m.SaveVrsta(ctxRaz, v))
	v = vrsta("cavli")
	v.Aktivna = false
	nuzno(t, m.SaveVrsta(ctxRaz, v))
	nuzno(t, m.ArhivirajVrstu(ctxRaz, vrsta("svjetiljka-rucna")))
	nuzno(t, o.SaveKoeficijent(ctxRaz, Koeficijent{ID: KoeficijentID(obracun.Ured, obracun.BLD),
		Mjesto: string(obracun.Ured), Razred: string(obracun.BLD), K: probniKoeficijent}))
	nuzno(t, o.MakniBlagdan(ctxRaz, "bozic"))
}

// provjeriPromijenjeno traži sve iz promijeniZadano, i da je ostalo zadano
func provjeriPromijenjeno(t *testing.T, racunala ...*cvor) {
	t.Helper()
	for _, c := range racunala {
		z := procitajZadano(t, c)
		if v := z.Vrste["dalekozor"]; v.Naziv != "Dalekozor 10x50" {
			t.Errorf("%s: promijenjena vrsta je %+v", c.ime, v)
		}
		if v, ima := z.Vrste["cavli"]; !ima || v.Aktivna {
			t.Errorf("%s: ugašena vrsta je %+v", c.ime, v)
		}
		if v, ima := z.Vrste["svjetiljka-rucna"]; ima {
			t.Errorf("%s: obrisana vrsta se vratila: %+v", c.ime, v)
		}
		if n := len(models.KatalogSredstava()) - 1; len(z.Vrste) != n {
			t.Errorf("%s: %d vrsta, očekivano %d", c.ime, len(z.Vrste), n)
		}
		if k := z.Koeficijenti[obracun.Ured][obracun.BLD]; k != probniKoeficijent {
			t.Errorf("%s: promijenjeni koeficijent je %v", c.ime, k)
		}
		if b, ima := z.Blagdani["bozic"]; ima {
			t.Errorf("%s: maknuti blagdan se vratio: %+v", c.ime, b)
		}
		if n := len(obracun.ZakonskiBlagdani()) - 1; len(z.Blagdani) != n {
			t.Errorf("%s: %d blagdana, očekivano %d", c.ime, len(z.Blagdani), n)
		}
	}
}

// istaKnjiga traži da računala imaju iste verzije zadanih zapisa: ništa nije
// ostalo ispod granice druge strane
func istaKnjiga(t *testing.T, racunala ...*cvor) {
	t.Helper()
	oznake := func(c *cvor) []string {
		verzije, err := c.rec.Since(ctxRaz, "", 0)
		nuzno(t, err)
		var out []string
		for _, v := range verzije {
			if slices.Contains([]string{EntityMtsVrste, EntityBlagdani, EntityKoeficijenti}, v.Entity) {
				out = append(out, v.VersionID)
			}
		}
		return out
	}
	prvo := oznake(racunala[0])
	for _, c := range racunala[1:] {
		if o := oznake(c); !slices.Equal(prvo, o) {
			t.Errorf("knjige računala %s i %s nisu iste: %d i %d verzija", racunala[0].ime, c.ime, len(prvo), len(o))
		}
	}
}

// Novo računalo ne vraća promijenjenu, ugašenu ni obrisanu vrstu,
// koeficijent ni blagdan: ni kad prvo prima ni kad prvo šalje, ni kad
// podaci do trećeg računala stižu preko njega, ni kad je knjiga u mreži
// sažeta. Isto ostaje i poslije ponovnog pokretanja.
func TestNovoRacunaloNeVracaPromijenjenoZadano(t *testing.T) {
	const novoIme, treceIme = "novo", "trece"
	type mreza struct{ staro, novo, trece *cvor }
	for ime, razmijeni := range map[string]func(t *testing.T, m mreza){
		"novo prvo prima": func(t *testing.T, m mreza) {
			posaljiNovo(t, m.staro, m.novo)
			posaljiNovo(t, m.novo, m.staro)
			posaljiNovo(t, m.novo, m.trece)
			posaljiNovo(t, m.trece, m.novo)
			posaljiNovo(t, m.novo, m.staro)
		},
		"novo prvo šalje": func(t *testing.T, m mreza) {
			posaljiNovo(t, m.novo, m.staro)
			posaljiNovo(t, m.staro, m.novo)
			posaljiNovo(t, m.trece, m.novo)
			posaljiNovo(t, m.novo, m.trece)
			posaljiNovo(t, m.novo, m.staro)
		},
		"dva nova prije mreže": func(t *testing.T, m mreza) {
			posaljiNovo(t, m.novo, m.trece)
			posaljiNovo(t, m.trece, m.novo)
			posaljiNovo(t, m.trece, m.staro)
			posaljiNovo(t, m.staro, m.trece)
			posaljiNovo(t, m.trece, m.novo)
		},
		"poslije sažimanja": func(t *testing.T, m mreza) {
			_, err := m.staro.rec.Compact(ctxRaz, time.Now().Add(time.Hour))
			nuzno(t, err)
			posaljiNovo(t, m.staro, m.novo)
			posaljiNovo(t, m.novo, m.trece)
			posaljiNovo(t, m.trece, m.novo)
			posaljiNovo(t, m.novo, m.staro)
		},
	} {
		t.Run(ime, func(t *testing.T) {
			m := mreza{noviCvor(t, "ured"), noviCvor(t, novoIme), noviCvor(t, treceIme)}
			pokreni(t, m.staro)
			promijeniZadano(t, m.staro)
			provjeriPromijenjeno(t, m.staro)
			time.Sleep(2 * time.Millisecond) // nova računala kreću poslije izmjena
			pokreni(t, m.novo, m.trece)

			razmijeni(t, m)
			provjeriPromijenjeno(t, m.staro, m.novo, m.trece)
			istaKnjiga(t, m.staro, m.novo, m.trece)

			pokreni(t, m.staro, m.novo, m.trece)
			provjeriPromijenjeno(t, m.staro, m.novo, m.trece)
		})
	}
}

// Prvo računalo u mreži ima cijele zadane popise, a prva izmjena na njemu
// vrijedi i dođe na računalo koje je svoje zadano upisalo i prije i poslije
// nje.
func TestPrvoRacunaloImaZadanoIPrvaIzmjenaSeSiri(t *testing.T) {
	prvo, ranije, kasnije := noviCvor(t, "ured"), noviCvor(t, "ranije"), noviCvor(t, "kasnije")
	pokreni(t, prvo, ranije)
	z := procitajZadano(t, prvo)
	if len(z.Vrste) != len(models.KatalogSredstava()) || len(z.Blagdani) != len(obracun.ZakonskiBlagdani()) ||
		!reflect.DeepEqual(z.Koeficijenti, obracun.IORS2026) {
		t.Fatalf("zadano na prvom računalu: %d vrsta, %d blagdana, koeficijenti %v", len(z.Vrste), len(z.Blagdani), z.Koeficijenti)
	}
	posaljiNovo(t, prvo, ranije)
	posaljiNovo(t, ranije, prvo)
	if z2 := procitajZadano(t, ranije); !reflect.DeepEqual(z, z2) {
		t.Error("prije ijedne izmjene dva računala nemaju isto zadano")
	}

	promijeniZadano(t, prvo)
	time.Sleep(2 * time.Millisecond)
	pokreni(t, kasnije)
	for _, c := range []*cvor{ranije, kasnije} {
		posaljiNovo(t, prvo, c)
		posaljiNovo(t, c, prvo)
	}
	posaljiNovo(t, prvo, ranije)
	provjeriPromijenjeno(t, prvo, ranije, kasnije)
	istaKnjiga(t, prvo, ranije, kasnije)

	// i izmjena s novog računala vrijedi svuda
	v, err := NewMtsRepository(kasnije.db, kasnije.rec).GetVrsta(ctxRaz, "dalekozor")
	nuzno(t, err)
	v.Naziv = "Dalekozor 8x40"
	nuzno(t, NewMtsRepository(kasnije.db, kasnije.rec).SaveVrsta(ctxRaz, v))
	posaljiNovo(t, kasnije, prvo)
	posaljiNovo(t, prvo, ranije)
	for _, c := range []*cvor{prvo, ranije} {
		if v := procitajZadano(t, c).Vrste["dalekozor"]; v.Naziv != "Dalekozor 8x40" {
			t.Errorf("%s: izmjena s novog računala nije stigla: %+v", c.ime, v)
		}
	}
}

// Zadani popis se s izdanjem programa smije promijeniti. Novo računalo tada
// ne mijenja ni zadano koje mreža već ima, a zapis kojeg u njoj nema dobiju
// svi.
func TestZadanoIzRanijegIzdanjaOstaje(t *testing.T) {
	stari := Koeficijent{ID: KoeficijentID(obracun.Ured, obracun.BLD), Mjesto: string(obracun.Ured), Razred: string(obracun.BLD), K: 1.23}
	for _, prvoSalje := range []bool{false, true} {
		staro, novo := noviCvor(t, "ured"), noviCvor(t, "novo")
		sada := time.Now()
		nuzno(t, upisiZadano(ctxRaz, staro.db, staro.rec, EntityKoeficijenti, koeficijentUpsert,
			[]zadaniZapis{{id: stari.ID, sadrzaj: stari, args: koeficijentArgs(stari, sada)}}))
		time.Sleep(2 * time.Millisecond)
		pokreni(t, novo)
		redom := []*cvor{staro, novo}
		if prvoSalje {
			redom = []*cvor{novo, staro}
		}
		posaljiNovo(t, redom[0], redom[1])
		posaljiNovo(t, redom[1], redom[0])
		for _, c := range redom {
			z := procitajZadano(t, c)
			if k := z.Koeficijenti[obracun.Ured][obracun.BLD]; k != stari.K {
				t.Errorf("%s: zadani koeficijent iz ranijeg izdanja sada je %v", c.ime, k)
			}
			var n int
			nuzno(t, c.db.QueryRow(`SELECT count(*) FROM koeficijenti`).Scan(&n))
			if n != len(zadaniKoeficijenti(sada)) || len(z.Vrste) != len(models.KatalogSredstava()) {
				t.Errorf("%s: %d koeficijenata i %d vrsta", c.ime, n, len(z.Vrste))
			}
		}
		istaKnjiga(t, staro, novo)
	}
}

// Računalo koje je podatke mreže dobilo prije prvog punjenja ne upisuje
// ništa svoje, a obrisano ne vraća ni kad mu je popis ostao prazan
func TestZadanoSeNeUpisujePrekoPodatakaMreze(t *testing.T) {
	staro, novo := noviCvor(t, "ured"), noviCvor(t, "novo")
	pokreni(t, staro)
	o := NewObracunRepository(staro.db, staro.rec)
	for id := range procitajZadano(t, staro).Blagdani {
		nuzno(t, o.MakniBlagdan(ctxRaz, id))
	}
	pokreni(t, staro)
	posaljiNovo(t, staro, novo)
	pokreni(t, novo)
	for _, c := range []*cvor{staro, novo} {
		if z := procitajZadano(t, c); len(z.Blagdani) != 0 || len(z.Vrste) != len(models.KatalogSredstava()) {
			t.Errorf("%s: %d blagdana i %d vrsta", c.ime, len(z.Blagdani), len(z.Vrste))
		}
	}
	var svoje int
	nuzno(t, novo.db.QueryRow(`SELECT count(*) FROM record_versions WHERE node_id = 'novo'`).Scan(&svoje))
	if svoje != 0 {
		t.Errorf("novo računalo upisalo je %d svojih verzija", svoje)
	}
}

// Upis zadanog popisa koji ne prođe do kraja ne ostavi ništa, pa ga
// sljedeće pokretanje upiše cijelog
func TestPrekinutUpisZadanogNeOstaviPola(t *testing.T) {
	c := noviCvor(t, "ured")
	zapisi := zadaniKoeficijenti(time.Now())
	zapisi[len(zapisi)-1].args = nil
	if err := upisiZadano(ctxRaz, c.db, c.rec, EntityKoeficijenti, koeficijentUpsert, zapisi); err == nil {
		t.Fatal("neispravan zapis prošao je bez greške")
	}
	zapisi[len(zapisi)-1].id = ""
	if err := upisiZadano(ctxRaz, c.db, c.rec, EntityKoeficijenti, koeficijentUpsert, zapisi); err == nil {
		t.Fatal("zapis bez oznake prošao je bez greške")
	}
	for _, tablica := range []string{EntityKoeficijenti, "record_versions"} {
		if prazna, err := praznaTablica(ctxRaz, c.db, tablica); err != nil || !prazna {
			t.Errorf("u tablici %s ostalo je pola popisa: %v", tablica, err)
		}
	}
	pokreni(t, c)
	var n int
	nuzno(t, c.db.QueryRow(`SELECT count(*) FROM koeficijenti`).Scan(&n))
	if n != len(zapisi) {
		t.Errorf("poslije ponovnog pokretanja %d koeficijenata od %d", n, len(zapisi))
	}

	otkazan, otkazi := context.WithCancel(ctxRaz)
	otkazi()
	if err := upisiZadano(otkazan, c.db, c.rec, EntityKoeficijenti, koeficijentUpsert, nil); err == nil {
		t.Error("otkazan upis prošao je bez greške")
	}
}

// Greška baze pri punjenju i dopuni zadanih popisa ne prolazi šutke
func TestZadanoJavljaGreskuBaze(t *testing.T) {
	c := noviCvor(t, "ured")
	pokreni(t, c)
	_, err := c.db.Exec(`DROP TABLE mts_promet`)
	nuzno(t, err)
	if err := NewMtsRepository(c.db, c.rec).OsigurajKatalog(ctxRaz); err == nil {
		t.Error("dopuna kataloga bez tablice prometa prošla je bez greške")
	}
	c.db.Close()
	if err := NewObracunRepository(c.db, c.rec).Osiguraj(ctxRaz); err == nil {
		t.Error("punjenje postavki obračuna bez baze prošlo je bez greške")
	}
}
