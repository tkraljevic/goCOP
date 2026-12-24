package prognoza

import (
	"maps"
	"math"
	"slices"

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
// Kad se ni prethodno ručno nije slagalo s uređajem, isto vrijedi i za sate
// prije njega, i tako redom do ručnog koje se slagalo. Inače bi se skok samo
// preselio na ranije ručno.
//
// Vrijedi samo u računu prognoze: evidencija, arhiva i ono što se pokazuje
// kao izmjereno ostaju s vrijednostima uređaja.

// imaRucniVodostaj javlja da je u satu ručno očitan vodostaj, i kad je sat
// pripao uređaju.
func (s sirovoOcitanje) imaRucniVodostaj() bool {
	return s.rucno && s.cm.Valid || s.istisnuto.cm.Valid
}

// oznaciNeslaganje označi ručna očitanja koja se s uređajem ne slažu, od
// prvog u nizu (plato.Kvar.RucnaOd) do onoga koje je pokrenulo čekanje k.
// Očitanje točno u pola sata stoji i u satu prije (poSatu), pa se označi i
// taj sat: inače bi ručno bilo samo sebi prethodno, a uređaj prije njega
// ostao u računu. Kad je u satu prije drugo, ranije ručno, ono se slagalo.
func oznaciNeslaganje(sati map[int64]sirovoOcitanje, k plato.Kvar) {
	if k.RucnaOd.IsZero() {
		return
	}
	od := k.RucnaOd.Unix()
	for t := slices.Min(SatiZaOcitanje(od)); t <= k.Od.Unix()/3600; t++ {
		if s := sati[t]; s.imaRucniVodostaj() && s.rucnoKad >= od {
			s.neSlazeSe = true
			sati[t] = s
		}
	}
}

// zadnjeNeslaganje je sat zadnjeg ručnog očitanja koje se s uređajem ne
// slaže: od njega uređaj čeka.
func zadnjeNeslaganje(letva map[int64]sirovoOcitanje) (int64, bool) {
	zadnji, ima := int64(0), false
	for t, s := range letva {
		if s.neSlazeSe && (!ima || t > zadnji) {
			zadnji, ima = t, true
		}
	}
	return zadnji, ima
}

// prethodnoRucno je sat zadnjeg ručnog vodostaja prije sata b, i kad je taj
// sat pripao uređaju.
func prethodnoRucno(letva map[int64]sirovoOcitanje, b int64) (int64, bool) {
	for t := b - 1; t >= b-1-RekonstrukcijaProsla; t-- {
		if letva[t].imaRucniVodostaj() {
			return t, true
		}
	}
	return 0, false
}

// popuniPrijeRucnih zamijeni sate uređaja prije ručnih očitanja koja se s
// uređajem ne slažu, razmak po razmak od zadnjeg takvog ručnog unatrag.
// Vraća te razmake; kratak je bez popunjenih sati (Sati je nula). Stane na
// ručnom koje se slagalo, kad je prethodno ručno starije od
// RekonstrukcijaProsla i kad susjedi ne daju dovoljno sati: od tog razmaka
// unatrag ostaje uređaj. U zadnja dva slučaja uredjaj je true, a b je sat
// ručnog pred kojim je uređaj ostao.
func popuniPrijeRucnih(letva map[int64]sirovoOcitanje, susjedi []Susjed, nizovi map[string]map[int64]sirovoOcitanje) (out []RekonstruiranaRupa, b int64, uredjaj bool) {
	b, dalje := zadnjeNeslaganje(letva)
	for dalje {
		a, ima := prethodnoRucno(letva, b)
		if !ima {
			return out, b, true
		}
		dalje = letva[a].neSlazeSe // čita se prije nego što sat a pripadne ručnom
		r, ok := popuniIzmedjuRucnih(letva, a, b, susjedi, nizovi)
		if !ok {
			return out, b, true
		}
		out = append(out, r)
		b = a
	}
	return out, b, false
}

// premostiPrijeRucnih priprema letvu iz koje se popunjava druga (susjed ili
// letva s druge obale), da njezina razlika između uređaja i ručnog ne uđe u
// drugu letvu kao skok. Kratak razmak prije ručnog koje se s uređajem ne
// slaže zamijeni pravac između dva ručna, a u duljem ostaje uređaj, jer se
// susjedi susjeda ne čitaju. Ručno na kraju takvog razmaka i sve iza njega
// tada se miče, pa druga letva vidi samo uređaj.
func premostiPrijeRucnih(letva map[int64]sirovoOcitanje) {
	razmaci, prvo, uredjaj := popuniPrijeRucnih(letva, nil, nil)
	if uredjaj {
		maps.DeleteFunc(letva, func(t int64, _ sirovoOcitanje) bool { return t >= prvo })
		return
	}
	for _, r := range razmaci {
		a, b := letva[r.Zadnje].cm.Int64, letva[r.Sljedece].cm.Int64
		for t := r.Zadnje + 1; t < r.Sljedece; t++ {
			udio := float64(t-r.Zadnje) / float64(r.Sljedece-r.Zadnje)
			upisiCm(letva, t, a+int64(math.Round(float64(b-a)*udio)))
		}
	}
}

// popuniIzmedjuRucnih zamijeni sate uređaja između ručnih očitanja iz sati a
// i b. Kratak razmak (najviše RekonstrukcijaOd sati) ostane prazan i premosti
// ga račun, pravcem između dva ručna (Niz.U), pa ondje susjed ne treba. Dulji
// popuni rekonstrukcija, a letva ostaje kakva jest kad susjedi ne daju
// dovoljno sati (premoscivo).
func popuniIzmedjuRucnih(letva map[int64]sirovoOcitanje, a, b int64, susjedi []Susjed, nizovi map[string]map[int64]sirovoOcitanje) (RekonstruiranaRupa, bool) {
	if b-a-1 <= RekonstrukcijaOd {
		izbaciUredjajIzmedju(letva, a, b)
		return RekonstruiranaRupa{Zadnje: a, Sljedece: b}, true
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

// izbaciUredjajIzmedju miče sate uređaja od sata a do sata b. Sat a tada
// pripada ručnom.
func izbaciUredjajIzmedju(letva map[int64]sirovoOcitanje, a, b int64) {
	for t := a; t < b; t++ {
		if !letva[t].rucno {
			izbaciUredjaj(letva, t)
		}
	}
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
