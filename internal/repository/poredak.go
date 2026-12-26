package repository

import (
	"bytes"
	"sort"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"gocop/internal/models"
)

// uzorakPretrage slaže LIKE uzorak malim slovima za cijeli Unicode, za upite
// s funkcijom mala_slova(...) prijavljenom u internal/db.
func uzorakPretrage(term string) string {
	return "%" + strings.ToLower(term) + "%"
}

// hrvatskiKljucevi izračuna ključ poretka po hrvatskoj abecedi jednom po
// stavci, istim pravilom kao popis korisnika (collate.New(language.Croatian)).
func hrvatskiKljucevi[T any](stavke []T, tekst func(T) string) [][]byte {
	c := collate.New(language.Croatian)
	var buf collate.Buffer
	kljucevi := make([][]byte, len(stavke))
	for i, s := range stavke {
		k := c.KeyFromString(&buf, tekst(s))
		kljucevi[i] = append([]byte(nil), k...)
		buf.Reset()
	}
	return kljucevi
}

// sloziHrvatski slaže niz stabilno po hrvatskoj abecedi, istim pravilom kao
// poAbecedi u user_repo.go (collate.New(language.Croatian)).
func sloziHrvatski[T any](stavke []T, tekst func(T) string) {
	if len(stavke) < 2 {
		return
	}
	kljucevi := hrvatskiKljucevi(stavke, tekst)
	red := make([]int, len(stavke))
	for i := range red {
		red[i] = i
	}
	sort.SliceStable(red, func(i, j int) bool {
		return bytes.Compare(kljucevi[red[i]], kljucevi[red[j]]) < 0
	})
	kopija := append([]T(nil), stavke...)
	for i, idx := range red {
		stavke[i] = kopija[idx]
	}
}

// sloziObjekte slaže objekte po području, vrsti pa hrvatskoj abecedi naziva.
func sloziObjekte(stavke []models.Structure) {
	c := collate.New(language.Croatian)
	sort.SliceStable(stavke, func(i, j int) bool {
		a, b := stavke[i], stavke[j]
		if a.AreaID != b.AreaID {
			return a.AreaID < b.AreaID
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return c.CompareString(a.Name, b.Name) < 0
	})
}

// sloziSkladista slaže skladišta po sektoru, području, središnjem najprije pa
// po hrvatskoj abecedi naziva.
func sloziSkladista(stavke []models.Skladiste) {
	c := collate.New(language.Croatian)
	sort.SliceStable(stavke, func(i, j int) bool {
		a, b := stavke[i], stavke[j]
		if a.Sektor != b.Sektor {
			return a.Sektor < b.Sektor
		}
		if a.AreaID != b.AreaID {
			return a.AreaID < b.AreaID
		}
		if a.Centralno != b.Centralno {
			return a.Centralno
		}
		return c.CompareString(a.Naziv, b.Naziv) < 0
	})
}

// sloziTeritorijeDionice slaže ugrožena područja dionice po hrvatskoj abecedi
// županije, grada/općine pa naselja.
func sloziTeritorijeDionice(stavke []models.SectionTerritory) {
	c := collate.New(language.Croatian)
	sort.SliceStable(stavke, func(i, j int) bool {
		a, b := stavke[i], stavke[j]
		if cmp := c.CompareString(a.CountyName, b.CountyName); cmp != 0 {
			return cmp < 0
		}
		if cmp := c.CompareString(a.MunicipalityName, b.MunicipalityName); cmp != 0 {
			return cmp < 0
		}
		return c.CompareString(a.SettlementName, b.SettlementName) < 0
	})
}
