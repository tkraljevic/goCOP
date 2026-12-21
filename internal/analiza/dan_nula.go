package analiza

import (
	"cmp"
	"slices"

	"gocop/internal/prognoza"
)

// Dan 0 dnevnog izdanja je izmjereni srednjak 24 sata do sata izdanja, kakav
// je model izračunao u tom satu (DnevniIzSatnog), dok za kvar još nije znao.
// Paket ga briše kad ga je moglo dirnuti očitanje u kvaru. Model sat letve
// uzima iz najbližeg očitanja (prognoza.KadSata), sate bez očitanja puni s
// druge obale i iz susjeda (popuniRupe), a rupu do 12 sati premošćuje
// (Niz.U). Prenesenoj letvi i letvi s prognozom unatrag dan 0 je dan 0
// izvora, uz pomak iz zadnjeg mjerenja do sata izdanja. Što se iz arhive ne da točno znati (je li model
// sat stvarno popunio, i iz kojeg susjeda), paket uzima kao da jest: bolje
// izbrisati više nego propustiti.

// rubRekonstrukcije je koliko sati prije prozora model smije gledati kad puni
// rupu iz susjeda: cijela rupa i najveći zastoj uzvodnog susjeda.
func rubRekonstrukcije() int64 {
	var z int64
	for _, susjedi := range prognoza.Rekonstrukcije {
		for _, s := range susjedi {
			z = max(z, s.Zastoj)
		}
	}
	return prognoza.RekonstrukcijaProsla + 1 + z
}

// mjereno je izmjereni vodostaj letve. Greška čitanja pamti se (prva), a do
// tada vraća prazan niz, pa redak s greškom ne izlazi.
func (s *slaganje) mjereno(letva string) *izmjereno {
	m, err := s.izmjereniNiz(letva, "vodostaj")
	if err != nil {
		s.greskaMjerenog = cmp.Or(s.greskaMjerenog, err)
		return &izmjereno{kljuc: kljucNiza{letva, "vodostaj"}}
	}
	return m
}

// danNulaUKvaru javlja je li dan 0 izdanja letve, srednjak 24 sata do sata
// cilj, mogao doći iz očitanja u kvaru.
func (s *slaganje) danNulaUKvaru(letva string, izdano, cilj int64) bool {
	if izvori, puni, ima := prenesena(letva); ima {
		return s.prenesenaUKvaru(letva, izvori, puni, izdano, cilj)
	}
	return s.prozorUKvaru(letva, cilj-23, cilj, izdano)
}

// prenesena su izvori letve kojoj model dnevnu prognozu prenosi s drugih
// letava, i puni li model njezine rupe kad računa pomak. Prenesenoj letvi
// puni ih drugom obalom i susjedima; letvi s prognozom unatrag (dnevneUnatrag)
// izvor je jedna letva, a pomak (pomakUnatrag) čita samo vlastito mjereno.
func prenesena(letva string) (izvori []string, puni, ima bool) {
	for _, p := range prognoza.PreneseneLetve {
		if p.Letva == letva {
			return p.Izvori, true, true
		}
	}
	for _, u := range prognoza.UnatragLetve {
		if u.Letva == letva {
			return []string{u.Izvor}, false, true
		}
	}
	return nil, false, false
}

// prenesenaUKvaru: dan 0 prenesene letve je dan 0 njezinih izvora uz pomak
// koji model računa iz zadnjeg sata letve i svakog izvora do sata izdanja.
// Dan 0 završava u satu izdanja, pa je zadnji sat izvora u njegovu prozoru
// i gleda se s njim.
func (s *slaganje) prenesenaUKvaru(letva string, izvori []string, puni bool, izdano, cilj int64) bool {
	return slices.ContainsFunc(izvori, func(l string) bool { return s.prozorUKvaru(l, cilj-23, cilj, izdano) }) ||
		s.pomakDiran(letva, puni, izdano)
}

// pomakDiran: model uzima zadnji sat niza do sata izdanja, ako nije stariji
// od ZaostatakVrha sati (mjerenoDo); uz puni sat bez vlastitog očitanja
// mogao je biti popunjen, pa se gleda i ono što ga puni.
func (s *slaganje) pomakDiran(letva string, puni bool, izdano int64) bool {
	m := s.mjereno(letva)
	for h := izdano; h >= izdano-prognoza.ZaostatakVrha; h-- {
		if m.ima(h) {
			return s.vlastitiDiran(m, h)
		}
		if puni && s.punjenjeDirano(m, h, izdano) {
			return true
		}
	}
	return false
}

// prozorUKvaru javlja je li srednjak sati od–do letve, kako ga model računa
// u satu izdanja, mogao doći iz očitanja u kvaru: redak popisa koji siječe
// prozor, s pola sata koje pravilo sata seže, sat prozora uzet iz očitanja u
// kvaru, sat prozora bez očitanja koji je popunjen iz kvara, i sat prije
// prozora iz kojeg je model premostio rupu.
func (s *slaganje) prozorUKvaru(letva string, od, do, izdano int64) bool {
	m := s.mjereno(letva)
	if s.sijeceNiz(m.kljuc, od*3600-1800, do*3600+1800) {
		return true
	}
	for h := od; h <= do; h++ {
		if m.los(h) || !m.ima(h) && s.punjenjeDirano(m, h, izdano) {
			return true
		}
	}
	return s.premostenoDirano(m, od, do, izdano)
}

// premostenoDirano: model premošćuje rupu između zadnjeg sata prije prozora
// i prvog sata u prozoru kad nisu dalje od NajveciRazmak sati. Druga obala
// puni sve sate ili nijedan (PopuniSirovo), pa se gledaju oba niza: vlastiti,
// s rupama koje su možda popunili susjedi, i vlastiti s drugom obalom.
func (s *slaganje) premostenoDirano(m *izmjereno, od, do, izdano int64) bool {
	if premosteno(od, do, m.ima, func(h int64) bool { return s.vlastitiDiran(m, h) },
		func(h int64) bool { return s.rekonstrukcijaDirana(m, h, izdano) }) {
		return true
	}
	d := s.drugaObala(m.kljuc.letva)
	return premosteno(od, do, func(h int64) bool { return m.ima(h) || d.ima(h) },
		func(h int64) bool { return s.satObaleDiran(m, d, h) }, func(int64) bool { return false })
}

// premosteno javlja je li model mogao premostiti rupu prije prozora od–do iz
// kvara, uz niz koji ima sate ima: sat niza prije prozora iz kojeg premošćuje
// je diran, ili je diran sat rupe između njega i prozora koji je možda
// popunjen (rupa).
func premosteno(od, do int64, ima, diran, rupa func(int64) bool) bool {
	n, imaN := prviSat(od, do, ima)
	if ima(od) || !imaN {
		return false
	}
	for k := od - 1; k >= n-prognoza.NajveciRazmak; k-- {
		if ima(k) {
			return diran(k)
		}
		if rupa(k) {
			return true
		}
	}
	return false
}

// prviSat je prvi sat od–do koji niz ima.
func prviSat(od, do int64, ima func(int64) bool) (int64, bool) {
	for h := od; h <= do; h++ {
		if ima(h) {
			return h, true
		}
	}
	return 0, false
}

// satObaleDiran: sat niza s drugom obalom je vlastiti, a kad ga letva nema,
// sat druge obale.
func (s *slaganje) satObaleDiran(m, d *izmjereno, h int64) bool {
	if m.ima(h) {
		return s.vlastitiDiran(m, h)
	}
	return s.vlastitiDiran(d, h)
}

// drugaObala je izmjereni vodostaj letve s druge obale; letva bez nje dobiva
// prazan niz.
func (s *slaganje) drugaObala(letva string) *izmjereno {
	if d, ima := prognoza.DrugaObala(letva); ima {
		return s.mjereno(d)
	}
	return &izmjereno{}
}

// punjenjeDirano javlja je li sat h, koji letva nema, mogao biti popunjen iz
// kvara: sat druge obale (PopuniSirovo) ili rupa koju puni susjed.
func (s *slaganje) punjenjeDirano(m *izmjereno, h, izdano int64) bool {
	if d := s.drugaObala(m.kljuc.letva); d.ima(h) && s.vlastitiDiran(d, h) {
		return true
	}
	return s.rekonstrukcijaDirana(m, h, izdano)
}

// rekonstrukcijaDirana: rupu letve između vlastitih sati a i b model puni iz
// susjeda (popuniProslu) kad je dulja od RekonstrukcijaOd i nije dulja od
// RekonstrukcijaProsla sati, a iza zadnjeg sata do izdanja (popuniTraje)
// najviše RekonstrukcijaTraje sati.
func (s *slaganje) rekonstrukcijaDirana(m *izmjereno, h, izdano int64) bool {
	susjedi, ima := prognoza.Rekonstrukcije[m.kljuc.letva]
	a, imaA := m.prije(h)
	if !ima || !imaA {
		return false
	}
	if b, imaB := m.poslije(h, izdano); imaB {
		rupa := b - a - 1
		return rupa > prognoza.RekonstrukcijaOd && rupa <= prognoza.RekonstrukcijaProsla &&
			s.proslaDirana(m, susjedi, []int64{a, b, h}, izdano)
	}
	return h-a <= prognoza.RekonstrukcijaTraje && s.trajeDirana(m, susjedi, a, h, izdano)
}

// proslaDirana: prošlu rupu model puni iz krajeva letve (a, b) i susjeda u
// istim satima i satu rupe, pomaknutima za zastoj (prosliSat).
func (s *slaganje) proslaDirana(m *izmjereno, susjedi []prognoza.Susjed, sati []int64, izdano int64) bool {
	if s.vlastitiDiran(m, sati[0]) || s.vlastitiDiran(m, sati[1]) {
		return true
	}
	return slices.ContainsFunc(susjedi, func(su prognoza.Susjed) bool { return s.susjedDiran(su, sati, izdano) })
}

// trajeDirana: rupu koja traje model puni iz zadnjeg sata letve a i promjene
// uzvodnog susjeda od tada (trajeSat).
func (s *slaganje) trajeDirana(m *izmjereno, susjedi []prognoza.Susjed, a, h, izdano int64) bool {
	if s.vlastitiDiran(m, a) {
		return true
	}
	return slices.ContainsFunc(susjedi, func(su prognoza.Susjed) bool {
		return su.Traje > 0 && su.Zastoj >= 0 && s.susjedDiran(su, []int64{a, h}, izdano)
	})
}

// susjedDiran javlja je li koji od sati susjeda, pomaknutih za zastoj, mogao
// doći iz kvara. Susjedu model sate prije toga dopuni s druge obale; sat
// poslije izdanja model nije imao.
func (s *slaganje) susjedDiran(su prognoza.Susjed, sati []int64, izdano int64) bool {
	n, d := s.mjereno(su.Letva), s.drugaObala(su.Letva)
	return slices.ContainsFunc(sati, func(t int64) bool {
		h := t - su.Zastoj
		switch {
		case h > izdano:
			return false
		case n.ima(h):
			return s.vlastitiDiran(n, h)
		}
		return d.ima(h) && s.vlastitiDiran(d, h)
	})
}

// vlastitiDiran javlja je li sat h niza mogao doći iz kvara: model mu je dao
// očitanje u kvaru, ili sat siječe redak popisa s vremenom.
func (s *slaganje) vlastitiDiran(m *izmjereno, h int64) bool {
	return m.los(h) || s.sijeceNiz(m.kljuc, h*3600-1800, h*3600+1800)
}

// ima javlja ima li model sat h iz vlastitog očitanja.
func (m *izmjereno) ima(h int64) bool {
	_, ima := m.kad[h]
	return ima
}

// los javlja je li model satu h dao očitanje u kvaru.
func (m *izmjereno) los(h int64) bool {
	sek, ima := m.kad[h]
	return ima && m.lose[sek]
}

// prije je zadnji vlastiti sat prije h.
func (m *izmjereno) prije(h int64) (int64, bool) {
	i, _ := slices.BinarySearch(m.redom, h)
	if i == 0 {
		return 0, false
	}
	return m.redom[i-1], true
}

// poslije je prvi vlastiti sat poslije h, najkasnije u satu izdanja.
func (m *izmjereno) poslije(h, izdano int64) (int64, bool) {
	i, _ := slices.BinarySearch(m.redom, h+1)
	if i == len(m.redom) || m.redom[i] > izdano {
		return 0, false
	}
	return m.redom[i], true
}
