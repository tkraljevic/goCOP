package prognoza

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// kvarRupe je kvar mjernog uređaja letve od sata od; prognoza ga ne uzima
// kad ga susjed potvrđuje.
func kvarRupe(letva string, od int64, potvrden bool) KvarMjerila {
	k := KvarMjerila{Letva: letva, Kvar: plato.Kvar{Vrsta: plato.Odskocio, Od: time.Unix(od*3600, 0)}}
	if potvrden {
		k.Susjed = &plato.Pomak{Letva: "susjed"}
	}
	return k
}

func TestOpisRupeOdKvara(t *testing.T) {
	const z = 500000
	iz := []Susjed{{Letva: "gornja", Zastoj: 2}}
	tocnost := "; u provjeri na starim mjerenjima 95 % procjena bilo je unutar ±9 cm"
	traje := RekonstruiranaRupa{Zadnje: z, Sati: 30, Iz: iz, Tocnost: 9}
	zavrsena := RekonstruiranaRupa{Zadnje: z, Sljedece: z + 31, Sati: 30, Iz: iz, Tocnost: 9}
	slucajevi := map[string]struct {
		r    RekonstruiranaRupa
		want string
	}{
		"prava rupa traje": {traje,
			"nema mjerenja od " + satOpisa(z) + "; 30 h izračunato je iz kretanja vode letve gornja 2 h uzvodno" + tocnost},
		"prava rupa završila": {zavrsena,
			"mjerenja od " + satOpisa(z) + " do " + satOpisa(z+31) + " nema (30 h), a vodostaj je izračunat iz letve gornja 2 h uzvodno" + tocnost},
	}
	traje.KvarOd, zavrsena.KvarOd = z+1, z+1
	slucajevi["kvar traje"] = struct {
		r    RekonstruiranaRupa
		want string
	}{traje, "mjerni uređaj je u kvaru od " + satOpisa(z+1) + "; 30 h izračunato je iz kretanja vode letve gornja 2 h uzvodno" + tocnost}
	slucajevi["kvar završio"] = struct {
		r    RekonstruiranaRupa
		want string
	}{zavrsena, "mjerni uređaj je bio u kvaru od " + satOpisa(z+1) + " do " + satOpisa(z+31) + " (30 h), a vodostaj je izračunat iz letve gornja 2 h uzvodno" + tocnost}
	for ime, c := range slucajevi {
		if got := c.r.Opis(); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", ime, got, c.want)
		}
	}
}

func TestKvaroviRupa(t *testing.T) {
	const z = 500000
	ctx := sBiljeznikomKvarova(context.Background())
	for _, k := range []KvarMjerila{
		kvarRupe("srednja", z+6, true),
		kvarRupe("srednja", z+2, true),
		kvarRupe("srednja", z+1, false), // susjed ga ne potvrđuje, prognoza ga uzima
		kvarRupe("srednja", z, true),    // počeo prije rupe
		kvarRupe("srednja", z+40, true), // počeo nakon završene rupe
		kvarRupe("donja", z+1, true),
	} {
		zabiljeziKvar(ctx, k)
	}
	rupe := []RekonstruiranaRupa{{Zadnje: z}, {Zadnje: z, Sljedece: z + 3}, {Zadnje: z, Sljedece: z + 2}}
	kvaroviRupa(ctx, "srednja", rupe)
	for i, want := range []int64{z + 2, z + 2, 0} {
		if rupe[i].KvarOd != want {
			t.Errorf("rupa %d: kvar od %d, želim %d", i, rupe[i].KvarOd, want)
		}
	}
	bez := []RekonstruiranaRupa{{Zadnje: z}}
	kvaroviRupa(context.Background(), "srednja", bez)
	if bez[0].KvarOd != 0 {
		t.Errorf("bez bilježnika: %+v", bez[0])
	}
}

// Rupa iza ručnog očitanja usred kvara je od kvara: uređaj javlja, samo ga
// prognoza ne uzima. Kad je kvar završio u satu ručnog, a uređaj poslije toga
// šuti, mjerenja stvarno nema.
func TestRupaIzaRucnogUsredKvara(t *testing.T) {
	const z = 500000
	for ime, x := range map[string]struct {
		od, do int64
		ceka   models.StanjeCekanja
		want   string
	}{
		"ručno usred kvara":          {z - 8, z + 30, "", "mjerni uređaj je u kvaru od " + satOpisa(z-8)},
		"ručno u prvom satu kvara":   {z, z + 30, "", "mjerni uređaj je u kvaru od " + satOpisa(z)},
		"čeka od ručnog":             {z, z + 30, models.CekaDrugoRucno, "vrijednosti mjernog uređaja od " + satOpisa(z) + " čekaju ručno očitanje"},
		"kvar pokriva samo prvi sat": {z - 8, z + 1, "", "mjerni uređaj je u kvaru od " + satOpisa(z-8)},
		"kvar završio s ručnim":      {z - 8, z, "", "nema mjerenja od " + satOpisa(z)},
	} {
		k := kvarRupe("srednja", x.od, true)
		k.Do, k.CekaRucno = time.Unix(x.do*3600, 0), x.ceka
		ctx := sBiljeznikomKvarova(context.Background())
		zabiljeziKvar(ctx, k)
		rupe := []RekonstruiranaRupa{{Zadnje: z, Sati: 24}}
		kvaroviRupa(ctx, "srednja", rupe)
		if got := rupe[0].zasto(); got != x.want {
			t.Errorf("%s: „%s”, želim „%s”", ime, got, x.want)
		}
	}
}

func TestZamjenaPiseKvarUredjaja(t *testing.T) {
	zadnji := time.Date(2026, 10, 2, 5, 0, 0, 0, time.UTC)
	sada := zadnji.Unix() / 3600
	c := DnevniCilj{Letva: "cilj-k", Ulazi: []string{"ulaz-k"}}
	o := dnevneProbe(t, zadnji, []DnevniCilj{c}, map[string][]*DnevniModel{"cilj-k": {{Cilj: c}}},
		map[string]int{"cilj-k": 300, "susjed-k": 200})
	dodajSatnaOcitanja(t, o.Ocitanja, "ulaz-k", zadnji.Add(-120*time.Hour), zadnji.Add(-60*time.Hour), func(int) int { return 150 })
	dodajPravcuKrivulju(t, o.Arhiva, 1, "ulaz-k", "2000-01-01", "")
	dodajPravcuKrivulju(t, o.Arhiva, 2, "susjed-k", "2000-01-01", "")
	postavi(t, &ZamjeneUlaza, map[string]ZamjenaUlaza{"ulaz-k": {Nacini: [][]DioZamjene{{{Letva: "susjed-k", Zastoj: -2}}}, Tocnost: 9}})
	ctx := sBiljeznikomKvarova(context.Background())
	zabiljeziKvar(ctx, kvarRupe("ulaz-k", sada-59, true))

	_, _, _, izbor, _, _, zam := o.dnevno(ctx, sada, zadnji.Add(-Unatrag))
	if r := zam["ulaz-k"]; len(r) != 1 || r[0].KvarOd != sada-59 {
		t.Fatalf("rupe: %+v", zam)
	}
	if opis := izbor["rekonstrukcija:ulaz-k"].Opis; !strings.HasPrefix(opis, "rekonstrukcija: mjerni uređaj je u kvaru od "+satOpisa(sada-59)+";") {
		t.Errorf("opis: %q", opis)
	}
}
