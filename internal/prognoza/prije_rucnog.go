package prognoza

import (
	"maps"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Sati mjernog uređaja prije ručnog očitanja koje se s njim ne slaže. Od tog
// ručnog uređaj čeka i prognoza ga ne uzima, a u satu prije u nizu je još
// stajao uređaj. Razliku između uređaja i ručnog lanac je tako čitao kao
// nagli porast ili pad vode i slao ga nizvodno. Zato prognoza ne uzima ni
// sate uređaja od prethodnog ručnog do tog ručnog. Popuni ih ista
// rekonstrukcija koja popunjava rupe: pravac između dva ručna i kretanje
// vode na susjednoj letvi. Kad je između dva ručna najviše RekonstrukcijaOd
// sati, ti sati ostanu prazni, a račun ih premosti kao i svaku kratku rupu
// (Odluke (24. 12. 2026.)).
//
// Vrijedi samo u računu prognoze: evidencija, arhiva i ono što se pokazuje
// kao izmjereno ostaju s vrijednostima uređaja.

// neSlazeSeSRucnim javlja je li čekanje uređaja pokrenulo ručno očitanje
// koje se s njim ne slaže. Čekanje poslije ispada počinje od uređaja, a ne
// od ručnog.
func neSlazeSeSRucnim(k plato.Kvar) bool {
	return k.CekaRucno == models.CekaDrugoRucno || k.CekaRucno == models.RazlikaVecaOd150
}

// oznaciNeslaganje označi ručno očitanje koje je pokrenulo čekanje k.
func oznaciNeslaganje(sati map[int64]sirovoOcitanje, k plato.Kvar) {
	sat := k.Od.Unix() / 3600
	if s := sati[sat]; neSlazeSeSRucnim(k) && s.rucno && s.cm.Valid {
		s.neSlazeSe = true
		sati[sat] = s
	}
}

// satNeslaganja je sat ručnog očitanja koje je pokrenulo čekanje.
func satNeslaganja(letva map[int64]sirovoOcitanje) (int64, bool) {
	for t, s := range letva {
		if s.neSlazeSe {
			return t, true
		}
	}
	return 0, false
}

// prethodnoRucno je sat zadnjeg ručnog vodostaja prije sata b, i kad je taj
// sat pripao uređaju.
func prethodnoRucno(letva map[int64]sirovoOcitanje, b int64) (int64, bool) {
	for t := b - 1; t >= b-1-RekonstrukcijaProsla; t-- {
		if s := letva[t]; s.rucno && s.cm.Valid || s.istisnuto.cm.Valid {
			return t, true
		}
	}
	return 0, false
}

// rucnaOkoNeslaganja su sat prethodnog ručnog i sat ručnog koje se s
// uređajem ne slaže.
func rucnaOkoNeslaganja(letva map[int64]sirovoOcitanje) (a, b int64, ima bool) {
	if b, ima = satNeslaganja(letva); !ima {
		return 0, 0, false
	}
	a, ima = prethodnoRucno(letva, b)
	return a, b, ima
}

// izbaciUredjajIzmedju miče sate uređaja od sata a do sata b. Sat a tada
// pripada ručnom.
func izbaciUredjajIzmedju(letva map[int64]sirovoOcitanje, a, b int64) {
	for t := a; t < b; t++ {
		if !letva[t].rucno {
			izbaciUredjaj(letva, t)
		}
	}
}

// izostaviKratko izostavi sate uređaja prije ručnog koje se s njim ne slaže
// kad je od prethodnog ručnog najviše RekonstrukcijaOd sati. Rekonstrukcija
// takvu rupu ne popunjava, nego je premosti račun, pravcem između dva ručna
// (Niz.U). Zato ovdje susjed ne treba.
func izostaviKratko(letva map[int64]sirovoOcitanje) {
	if a, b, ima := rucnaOkoNeslaganja(letva); ima && b-a-1 <= RekonstrukcijaOd {
		izbaciUredjajIzmedju(letva, a, b)
	}
}

// popuniPrijeRucnog zamijeni sate uređaja između prethodnog ručnog i ručnog
// koje se s uređajem ne slaže rekonstrukcijom. Letva ostaje kakva jest kad
// takvog ručnog nema, kad je prethodno starije od RekonstrukcijaProsla, kad
// je razmak kratak (izostaviKratko) i kad susjedi ne daju dovoljno sati
// (premoscivo).
func popuniPrijeRucnog(letva map[int64]sirovoOcitanje, susjedi []Susjed, nizovi map[string]map[int64]sirovoOcitanje) (RekonstruiranaRupa, bool) {
	a, b, ima := rucnaOkoNeslaganja(letva)
	if !ima {
		return RekonstruiranaRupa{}, false
	}
	bez := maps.Clone(letva)
	izbaciUredjajIzmedju(bez, a, b)
	r, ok := popuniProslu(bez, a, b, susjedi, nizovi)
	if !ok || !premoscivo(bez, a, b) {
		return RekonstruiranaRupa{}, false
	}
	clear(letva)
	maps.Copy(letva, bez)
	r.PrijeRucnog = true
	return r, true
}

// premoscivo javlja da niz između sati a i b nema rupe koju račun ne bi sam
// premostio (Niz.U).
func premoscivo(letva map[int64]sirovoOcitanje, a, b int64) bool {
	zadnji := a
	for t := a + 1; t <= b; t++ {
		if !letva[t].cm.Valid {
			continue
		}
		if t-zadnji > NajveciRazmak {
			return false
		}
		zadnji = t
	}
	return true
}
