package prognoza

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/skok"
)

// Sito kaže koja automatska očitanja letve prognoza ne uzima kao mjerenje:
// lažni skok, vrijednost iznad gornje granice letve i vrijednost koja još
// čeka potvrdu (bezSkokova) te sate kvara mjerila koji potvrđuje susjedna
// letva i vrijednosti uređaja koje čekaju ručno očitanje (bezZaglavljenih). Radi istim čitanjem i istim pravilima kao lanac
// (ucitajSirovo), samo bez napomena.
//
// Treba stranicama koje očitanja čitaju same, mimo izdanja: srednjak dana
// letve kojoj dane daju susjedi te jutro i mjerilo uzdužnog profila. Bez
// njega su računale i s očitanjima koja je lanac izbacio. Uređaj koji se
// pola dana držao daleko iznad rekorda letve tako je, uz miran satni lanac,
// dao porast od nekoliko metara u danima iz susjeda i brijeg na profilu.
//
// Uz to javlja sate svakog kvara koji prepoznavač nađe (Prosijano.UKvaru),
// i onoga koji lanac uzima, za srednjak dana.
type Sito struct {
	o *Osvjezivac
	// arhiva i arhivaPut su arhiva i staza njezine datoteke, za zadnju dobru
	// razinu koje u bazi čvora više nema (SArhivom); nil bez arhive
	arhiva    *sql.DB
	arhivaPut string
}

// NovoSito čita očitanja iz baze čvora, s pragovima skoka i prepoznavačem
// kvarova kakve ima i lanac. Bez prepoznavača (nil) izbacuje samo skokove.
func NovoSito(ocitanja *sql.DB, pragovi *skok.Pragovi, kvarovi PrepoznavacKvarova) *Sito {
	return &Sito{o: &Osvjezivac{Ocitanja: ocitanja, Pragovi: pragovi, Kvarovi: kvarovi}}
}

// SGranicom daje situ gornju granicu letve kakvu ima i lanac
// (Osvjezivac.Granica): automatsko očitanje iznad nje sito izbacuje, kao i
// skok pred njim. Vraća isto sito.
func (s *Sito) SGranicom(granica func(ctx context.Context, letva string) (models.GranicaLetve, bool)) *Sito {
	s.o.Granica = granica
	return s
}

// SCekanjemRucnog daje situ čekanje ručnog očitanja kakvo ima i lanac
// (Osvjezivac.CekanjeRucnog): vrijednosti uređaja koje čekaju ručno
// očitanje sito izbacuje dok ono ne stigne. Vraća isto sito.
func (s *Sito) SCekanjemRucnog(ceka func(ctx context.Context, letva string) (models.CekanjeRucnog, error)) *Sito {
	s.o.CekanjeRucnog = ceka
	return s
}

// Prosijano je što sito kaže o očitanjima letve u jednom razdoblju, po punim
// satima (od epohe). Sat očitanja je isti kao u lancu: najbliži puni.
type Prosijano struct {
	gledani  map[int64]bool // sati u kojima je sito vidjelo očitanje
	rucni    map[int64]bool // gledani sati koje je sito vodilo kao ručne
	izbaceni map[int64]bool // sati čije automatsko očitanje prognoza ne uzima
	uKvaru   map[int64]bool // sati automatskog očitanja unutar prepoznatog kvara mjerila
}

// Izbaceno javlja ne uzima li prognoza automatsko očitanje iz trenutka t.
func (p Prosijano) Izbaceno(t time.Time) bool { return p.izbaceni[satOcitanja(t.Unix())] }

// Gledano javlja je li sito vidjelo očitanje iz sata trenutka t. Očitanje
// koje nije vidjelo stiglo je poslije, pa o njemu ne govori ništa.
func (p Prosijano) Gledano(t time.Time) bool { return p.gledani[satOcitanja(t.Unix())] }

// Rucni javlja je li sito sat trenutka t vodilo kao ručni. O automatskom
// očitanju iz takvog sata sito ne kaže ništa: nije ga gledalo, pa ga ni ne
// izbacuje. Od dva očitanja u istom satu sito i lanac uzimaju ono bliže
// punom satu, a u istom trenutku ono koje je prije upisano.
func (p Prosijano) Rucni(t time.Time) bool { return p.rucni[satOcitanja(t.Unix())] }

// UKvaru javlja je li automatsko očitanje iz trenutka t unutar kvara mjerila
// koji je prepoznavač našao, i kad ga lanac uzima: susjedna letva kvar ne
// potvrđuje ili je uređaj vjerojatno na dnu mjerila (plato.Kvar.BezPrognoze).
// Za srednjak dana, koji bez dovoljno sati polazi od lanca, pa smije biti
// stroži od njega.
func (p Prosijano) UKvaru(t time.Time) bool { return p.uKvaru[satOcitanja(t.Unix())] }

// Izbacenih je koliko je sati sito izbacilo.
func (p Prosijano) Izbacenih() int { return len(p.izbaceni) }

// Prosij gleda automatska očitanja letve od od do do i kaže koja prognoza ne
// uzima. Ručno upisano očitanje sito ne dira. Pravila gledaju i razinu prije
// i očitanja poslije, pa razdoblje treba biti šire od onoga što se pokazuje.
// Kad se kvar ili čekanje ručnog ne da provjeriti, vraća grešku, kao
// ProsijOcitanja: stranica tada vrijednost iz kvara ne smije pokazati kao
// mjerenje. Lanac i dalje računa s onim što se dalo pročitati.
func (s *Sito) Prosij(ctx context.Context, letva string, od, do time.Time) (Prosijano, error) {
	// u bazi čvora vrijeme očitanja stoji u UTC-u
	sati, err := s.o.citajSate(ctx, letva, od.UTC(), do.UTC())
	if err != nil {
		return Prosijano{}, err
	}
	p, automatski := gledaniSati(sati)
	s.o.bezSkokova(ctx, letva, sati)
	kvarovi, err := s.o.kvaroviIIzbaci(ctx, letva, sati)
	if err != nil {
		return Prosijano{}, err
	}
	for sat, auto := range automatski {
		if _, ostao := sati[sat]; auto && !ostao {
			p.izbaceni[sat] = true
		}
	}
	p.uKvaru = satiUKvaru(automatski, kvarovi)
	return p, nil
}

// ProsijOcitanja je Prosij nad zadanim očitanjima letve, a ne nad živom
// tablicom: izvoz izdanja treba i očitanja koja su već u arhivi
// (ReadingRepository.List). Sat očitanja, skokovi i kvarovi idu istim
// pravilima, a greška prepoznavanja kvarova se vraća, kao u Prosij: izvoz
// tada ne smije uzeti sat u kvaru kao mjerenje. Očitanja idu redom upisa,
// kao iz tablice, pa od dva u istom trenutku sito i ovdje uzme prije
// upisano.
func (s *Sito) ProsijOcitanja(ctx context.Context, letva string, rs []models.Reading) (Prosijano, error) {
	rs = slices.Clone(rs)
	slices.SortStableFunc(rs, func(a, b models.Reading) int { return a.CreatedAt.Compare(b.CreatedAt) })
	sati := satiOcitanja(rs)
	p, automatski := gledaniSati(sati)
	s.o.bezSkokova(ctx, letva, sati)
	kvarovi, err := s.o.kvaroviIIzbaci(ctx, letva, sati)
	if err != nil {
		return Prosijano{}, err
	}
	for sat, auto := range automatski {
		if _, ostao := sati[sat]; auto && !ostao {
			p.izbaceni[sat] = true
		}
	}
	p.uKvaru = satiUKvaru(automatski, kvarovi)
	return p, nil
}

// satiOcitanja su očitanja po satima kao iz citajSate: na najbliži puni
// sat, bez očitanja koje nema ni vodostaja ni protoka, a ručno samo onako
// kako smije u račun (ocistiRucno).
func satiOcitanja(rs []models.Reading) map[int64]sirovoOcitanje {
	sati := noviSatiOcitanja()
	for _, rd := range rs {
		x := sirovoOcitanje{rucno: rd.Source == models.ReadingSourceManual}
		if rd.LevelCm != nil {
			x.cm = sql.NullInt64{Int64: int64(*rd.LevelCm), Valid: true}
		}
		if rd.FlowM3s != nil {
			x.q = sql.NullFloat64{Float64: *rd.FlowM3s, Valid: true}
		}
		x, bezVodostaja := ocistiRucno(x, rd.Quality, rd.VrstaBiljeske, rd.FlowMethod, rd.FlowNote)
		sati.dodaj(rd.MeasuredAt, x, bezVodostaja)
	}
	return sati.vrijednosti()
}

// gledaniSati je prosijano u kojem je svaki sat gledan, a nijedan još
// izbačen, i koji su od tih sati automatski.
func gledaniSati(sati map[int64]sirovoOcitanje) (Prosijano, map[int64]bool) {
	p := Prosijano{gledani: map[int64]bool{}, rucni: map[int64]bool{}, izbaceni: map[int64]bool{}}
	automatski := map[int64]bool{}
	for sat, x := range sati {
		p.gledani[sat], p.rucni[sat], automatski[sat] = true, x.rucno, !x.rucno
	}
	return p, automatski
}

// PotvrdjeniKvarovi su automatski prepoznati kvarovi mjernog uređaja letve
// od od do do čije sate prognoza ne uzima, jer ih je potvrdila susjedna
// letva. Ručnih oznaka tu nema: njih svježa arhiva čita sama. Po ovim
// kvarovima svježa arhiva izdvaja sate iz arhive (Odluke (19. 12. 2026.)).
// Greška prepoznavanja se vraća, a ne samo zapiše kao u lancu: svježa arhiva
// tada ne smije zaključiti da kvara nema.
func (s *Sito) PotvrdjeniKvarovi(ctx context.Context, letva string, od, do time.Time) ([]plato.Kvar, error) {
	if s.o.Kvarovi == nil {
		return nil, nil
	}
	sati, err := s.o.citajSate(ctx, letva, od.UTC(), do.UTC())
	if err != nil {
		return nil, err
	}
	s.o.bezSkokova(ctx, letva, sati)
	_, tocke := automatskiSati(sati)
	kvarovi, err := s.o.Kvarovi.Kvarovi(ctx, letva, tocke)
	if err != nil {
		return nil, err
	}
	var out []plato.Kvar
	for _, k := range kvarovi {
		if !k.CijeliUredjaj() && k.BezPrognoze() {
			out = append(out, k)
		}
	}
	return out, nil
}

// SatiSkoka su uzastopni puni sati, od prvog do zadnjeg, čija automatska
// očitanja pravilo skoka ne pušta u prognozu.
type SatiSkoka struct{ Od, Do time.Time }

// Skokovi su sati letve od od do do koje pravilo skoka ne pušta u prognozu
// (bezSkokova): lažan skok, vrijednost iznad gornje granice letve, očitanja
// poslije ispada dok se uređaj ne smiri i vrijednost koja još čeka iduće
// očitanje. Po njima svježa arhiva te sate izdvaja iz arhive, pa isto
// pravilo ne stoji na dva mjesta. Ručnih očitanja među njima nema. Skok se
// mjeri od zadnje dobre razine prije razdoblja, koliko god bila stara
// (satiSUvodom), pa se odluka o satu ne mijenja samo zato što je prošlo
// vrijeme.
func (s *Sito) Skokovi(ctx context.Context, letva string, od, do time.Time) ([]SatiSkoka, error) {
	sati, err := s.satiSUvodom(ctx, letva, od, do)
	if err != nil {
		return nil, err
	}
	ctx = sBiljeznikomSkokova(ctx)
	s.o.bezSkokova(ctx, letva, sati)
	var out []SatiSkoka
	for _, x := range skokoviIzdanja(ctx) { // redom sati
		kad := time.Unix(x.Sat*3600, 0).UTC()
		switch n := len(out); {
		case kad.Before(od):
		case n > 0 && kad.Sub(out[n-1].Do) == time.Hour:
			out[n-1].Do = kad
		default:
			out = append(out, SatiSkoka{Od: kad, Do: kad})
		}
	}
	return out, nil
}

// satiUKvaru su automatski sati unutar nekog od kvarova.
func satiUKvaru(automatski map[int64]bool, kvarovi []plato.Kvar) map[int64]bool {
	out := map[int64]bool{}
	for sat, auto := range automatski {
		if auto && slices.ContainsFunc(kvarovi, func(k plato.Kvar) bool { return k.U(time.Unix(sat*3600, 0)) }) {
			out[sat] = true
		}
	}
	return out
}
