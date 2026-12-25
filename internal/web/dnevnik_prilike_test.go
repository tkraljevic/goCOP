package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"testing"

	"gocop/internal/models"
)

// uvjeti su sva polja obrasca uvjeta kakva ih pokazuje stranica lista
func (p *listProba) uvjeti(t *testing.T) url.Values {
	t.Helper()
	w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stranica lista: %d", w.Code)
	}
	return poljaObrasca(t, w.Body.String(), p.put+"/uvjeti")
}

// prilike sprema obrazac uvjeta i vraća temperaturu, vjetar od i do, tlak i
// oborine koji su nakon toga u bazi
func (p *listProba) prilike(t *testing.T, f url.Values) [5]string {
	t.Helper()
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m == "" {
		t.Fatal("uvjeti nisu spremljeni")
	}
	sh, err := p.journalRepo.GetSheet(context.Background(), path.Base(p.put))
	if err != nil || sh == nil {
		t.Fatalf("list: %v", err)
	}
	return brojeviPrilika(sh)
}

func brojeviPrilika(sh *models.JournalSheet) [5]string {
	return [5]string{unosD(sh.Temperature, -1), unosD(sh.WindFrom, -1), unosD(sh.WindTo, -1), unosD(sh.Pressure, -1), unosD(sh.Precipitation, -1)}
}

// Obrazac uvjeta pokazuje prilike zaokružene. Tko promijeni samo ekipu, ne
// smije zaokruženo i spremiti; promijenjeno i ispražnjeno polje spremi se
// kako je upisano, a prazno nije nula.
func TestUvjetiListaCuvajuTocnePrilike(t *testing.T) {
	p := novaListProba(t)
	polja := [5]string{"temperature", "wind_from", "wind_to", "pressure", "precipitation"}
	tocno := [5]string{"-3,46", "0,28", "5,57", "1012,64", "7,28"}
	f := p.uvjeti(t)
	for i, ime := range polja {
		f.Set(ime, tocno[i])
	}
	if got := p.prilike(t, f); got != tocno {
		t.Fatalf("upisano %q, spremljeno %q", tocno, got)
	}

	f = p.uvjeti(t)
	for i, kratko := range [5]string{"-3", "0", "6", "1013", "7,3"} {
		if got := f.Get(polja[i]); got != kratko {
			t.Errorf("polje %s pokazuje %q, očekivano %q", polja[i], got, kratko)
		}
	}
	f.Set("label", "košnja")
	if got := p.prilike(t, f); got != tocno {
		t.Errorf("promijenjena samo ekipa: bilo %q, sad %q", tocno, got)
	}

	f = p.uvjeti(t)
	f.Set("temperature", "-4")
	f.Set("wind_from", "")
	f.Set("precipitation", "0")
	if got, zeli := p.prilike(t, f), [5]string{"-4", "", "5,57", "1012,64", "0"}; got != zeli {
		t.Errorf("promijenjena tri polja: %q, očekivano %q", got, zeli)
	}

	f = p.uvjeti(t)
	for _, ime := range polja {
		f.Set(ime, "")
	}
	if got := p.prilike(t, f); got != [5]string{} {
		t.Errorf("ispražnjena polja: %q", got)
	}
}
