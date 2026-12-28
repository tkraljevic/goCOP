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
	// stroge su prag skoka i gornja granica letve uz grešku kad se ne daju
	// pročitati (SaStrogimMjerama); nil vrijede one iz lanca
	stroge func(ctx context.Context, letva string) (plato.MjereSkoka, error)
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

// SaStrogimMjerama daje situ prag skoka i gornju granicu letve koji se ne
// zamjenjuju zadanima kad se arhiva ili registar ne daju pročitati
// (plato.Strogo.MjereSkoka): Skokovi i PotvrdjeniKvarovi tada vrate grešku.
// Vraća isto sito.
func (s *Sito) SaStrogimMjerama(mjere func(ctx context.Context, letva string) (plato.MjereSkoka, error)) *Sito {
	s.stroge = mjere
	return s
}

// mjere su prag skoka i gornja granica letve po kojima sito sudi.
func (s *Sito) mjere(ctx context.Context, letva string) (plato.MjereSkoka, error) {
	if s.stroge != nil {
		return s.stroge(ctx, letva)
	}
	return s.o.mjereSkoka(ctx, letva), nil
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
	oznake   []plato.Oznaka // ručne oznake kvara, s pravim početkom i krajem
}

// Izbaceno javlja ne uzima li prognoza automatsko očitanje iz trenutka t.
// Oznaka smije završiti usred sata, pa od dva očitanja istog sata jedno može
// biti pod njom, a drugo, koje je sito uzelo, poslije nje. Ono pod oznakom ne
// valja ni tada.
func (p Prosijano) Izbaceno(t time.Time) bool {
	return p.izbaceni[satOcitanja(t.Unix())] || p.podOznakom(t)
}

// OznacenKvar javlja pokriva li neka ručna oznaka kvara očitanje iz
// trenutka t (plato.Oznaka.Pokriva), i u satu s ručnim očitanjem.
func (p Prosijano) OznacenKvar(t time.Time) bool {
	return slices.ContainsFunc(p.oznake, func(o plato.Oznaka) bool { return o.Pokriva(t) })
}

// OznakaKvaraOd je početak ručne oznake kvara koja pokriva trenutak t; ok je
// false kad takve nema. Od više njih vrijedi najranija.
func (p Prosijano) OznakaKvaraOd(t time.Time) (od time.Time, ok bool) {
	for _, o := range p.oznake {
		if o.Pokriva(t) && (!ok || o.Od.Before(od)) {
			od, ok = o.Od, true
		}
	}
	return od, ok
}

// podOznakom javlja je li automatsko očitanje iz trenutka t, koje je sito
// gledalo, pod ručnom oznakom kvara.
func (p Prosijano) podOznakom(t time.Time) bool {
	return p.Gledano(t) && !p.Rucni(t) && p.OznacenKvar(t)
}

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
	p, automatski := gledaniSati(sati), automatskaOcitanja(sati)
	s.o.bezSkokova(ctx, letva, sati)
	kvarovi, err := s.o.kvaroviIIzbaci(ctx, letva, sati)
	if err != nil {
		return Prosijano{}, err
	}
	p.oznaciIzbacene(automatski, sati)
	p.uKvaru, p.oznake = satiUKvaru(automatski, kvarovi), rucneOznake(kvarovi)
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
	p, automatski := gledaniSati(sati), automatskaOcitanja(sati)
	s.o.bezSkokova(ctx, letva, sati)
	kvarovi, err := s.o.kvaroviIIzbaci(ctx, letva, sati)
	if err != nil {
		return Prosijano{}, err
	}
	p.oznaciIzbacene(automatski, sati)
	p.uKvaru, p.oznake = satiUKvaru(automatski, kvarovi), rucneOznake(kvarovi)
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
// izbačen.
func gledaniSati(sati map[int64]sirovoOcitanje) Prosijano {
	p := Prosijano{gledani: map[int64]bool{}, rucni: map[int64]bool{}, izbaceni: map[int64]bool{}}
	for sat, x := range sati {
		p.gledani[sat], p.rucni[sat] = true, x.rucno
	}
	return p
}

// automatskaOcitanja su automatska očitanja iz zadanih sati, po satu.
func automatskaOcitanja(sati map[int64]sirovoOcitanje) map[int64]sirovoOcitanje {
	automatski := map[int64]sirovoOcitanje{}
	for sat, x := range sati {
		if !x.rucno {
			automatski[sat] = x
		}
	}
	return automatski
}

// oznaciIzbacene upiše među izbačene automatske sate iz kojih su pravila
// maknula uređaj: takvog sata više nema ili je pripao ručnom očitanju
// (izbaciUredjaj).
func (p Prosijano) oznaciIzbacene(automatski, sati map[int64]sirovoOcitanje) {
	for sat := range automatski {
		if s, ostao := sati[sat]; !ostao || s.rucno {
			p.izbaceni[sat] = true
		}
	}
}

// PotvrdjeniKvarovi su automatski prepoznati kvarovi mjernog uređaja letve
// od od do do čije sate prognoza ne uzima, jer ih je potvrdila susjedna
// letva. Ručnih oznaka tu nema: njih svježa arhiva čita sama. Po ovim
// kvarovima svježa arhiva izdvaja sate iz arhive (Odluke (19. 12. 2026.)).
// Greška prepoznavanja se vraća, a ne samo zapiše kao u lancu: svježa arhiva
// tada ne smije zaključiti da kvara nema.
//
// Dok svojstva letve nisu naučena, sito stranice (plato.BezCekanja) zna samo
// za ručne oznake, pa ovdje nema ničega. Tada se ne čitaju ni očitanja ni
// arhiva, iz koje bi se prvo računao prag skoka: naslovna i popis letava
// odmah po pokretanju to pitaju za svaku letvu iznad praga.
func (s *Sito) PotvrdjeniKvarovi(ctx context.Context, letva string, od, do time.Time) ([]plato.Kvar, error) {
	if s.o.Kvarovi == nil || s.samoOznake(letva) {
		return nil, nil
	}
	mjere, err := s.mjere(ctx, letva)
	if err != nil {
		return nil, err
	}
	sati, err := s.o.citajSate(ctx, letva, od.UTC(), do.UTC())
	if err != nil {
		return nil, err
	}
	izbaciSkokove(ctx, letva, sati, mjere)
	_, tocke := automatskiSati(sati)
	kvarovi, err := s.o.Kvarovi.Kvarovi(ctx, letva, tocke)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(kvarovi), func(k plato.Kvar) bool { return k.CijeliUredjaj() || !k.BezPrognoze() }), nil
}

// samoOznake javlja da prepoznavač ne čeka učenje svojstava letve, a ona još
// nisu naučena.
func (s *Sito) samoOznake(letva string) bool {
	k, neCeka := s.o.Kvarovi.(interface{ Naucena(sifra string) bool })
	return neCeka && !k.Naucena(letva)
}

// satiUKvaru su automatski sati unutar nekog od kvarova.
func satiUKvaru(automatski map[int64]sirovoOcitanje, kvarovi []plato.Kvar) map[int64]bool {
	out := map[int64]bool{}
	for sat, x := range automatski {
		if slices.ContainsFunc(kvarovi, func(k plato.Kvar) bool { return x.uKvaru(sat, k) }) {
			out[sat] = true
		}
	}
	return out
}

// rucneOznake su ručne oznake među kvarovima.
func rucneOznake(kvarovi []plato.Kvar) []plato.Oznaka {
	var out []plato.Oznaka
	for _, k := range kvarovi {
		if k.Oznaka != nil {
			out = append(out, *k.Oznaka)
		}
	}
	return out
}
