package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

const novijiTekst = "noviji tekst vodočuvara"

// provjeriNovijiTekst: na listu je vodočuvarov noviji tekst, a uz njega i upis
// koji je u međuvremenu dodan
func (o *okolinaPrijava) provjeriNovijiTekst(t *testing.T, dan time.Time, upisa, prijava int) {
	t.Helper()
	l := o.vdListIzBaze(t, o.pero, dan)
	if l.Opis != novijiTekst || len(l.Upisi) != upisa || len(l.Prijave) != prijava {
		t.Errorf("na listu %q, upisa %d, prijava %d", l.Opis, len(l.Upisi), len(l.Prijave))
	}
}

// Objava prijave, bilješka rukovoditelja i akt ne prepisuju tekst koji je
// vodočuvar spremio nakon što su pročitali list.
func TestUpisNePrepisujeNovijiTekstLista(t *testing.T) {
	ctx, dan := context.Background(), vdDan(time.March, 10)
	for _, imaNacrt := range []bool{true, false} {
		priprema := func(t *testing.T) (*okolinaPrijava, func()) {
			o := novaOkolinaPrijava(t)
			o.naDan(dan)
			if imaNacrt {
				if _, err := o.vs.Spremi(ctx, o.pero, dan, vdUnos("stari tekst"), false); err != nil {
					t.Fatal(err)
				}
			}
			return o, func() {
				if _, err := o.vs.Spremi(ctx, o.pero, dan, vdUnos(novijiTekst), false); err != nil {
					t.Fatal(err)
				}
			}
		}
		t.Run("prijava", func(t *testing.T) {
			o, pisi := priprema(t)
			p := o.nacrt(t, dan, dan)
			_, bezLista, err := o.prijave.Objavi(ctx, o.pero, p.ID, nil, func(*models.PrijavaSTerena) ([]byte, error) {
				pisi()
				return []byte("%PDF-1.4\n%%EOF\n"), nil
			})
			if err != nil || bezLista != "" {
				t.Fatal(bezLista, err)
			}
			o.provjeriNovijiTekst(t, dan, 0, 1)
		})
		t.Run("bilješka rukovoditelja", func(t *testing.T) {
			o, pisi := priprema(t)
			o.vs.prijeSpremanja = func(context.Context) {
				o.vs.prijeSpremanja = nil
				pisi()
			}
			r := vdPperic(vdDuznost(models.RoleAreaLeader, 1, true))
			r.ID, r.Username, r.FullName = uuid.New(), "mmarkic", "Marko Markić"
			if _, err := o.vs.Upisi(ctx, models.NewUserPermissions(*r), r, o.pero.ID.String(), dan, "obilazak s rukovoditeljem"); err != nil {
				t.Fatal(err)
			}
			o.provjeriNovijiTekst(t, dan, 1, 0)
		})
		t.Run("akt", func(t *testing.T) {
			o, pisi := priprema(t)
			l, _, err := o.vs.listZaUpisPrograma(ctx, o.pero, dan)
			if err != nil {
				t.Fatal(err)
			}
			pisi()
			l.Upisi = append(l.Upisi, models.UpisRukovoditelja{UserID: uuid.NewString(), Ime: "Marko Markić", Kad: dan, Tekst: "akt"})
			if err := o.vs.repo.Save(ctx, l); err != nil {
				t.Fatal(err)
			}
			o.provjeriNovijiTekst(t, dan, 1, 0)
		})
	}
}

// Vodočuvarovo spremanje i predaja i dalje pišu svoj tekst, a drukčiji noviji
// tekst iz druge kartice zaustavi i jedno i drugo.
func TestVodocuvarPiseSvojTekst(t *testing.T) {
	ctx, dan, o := context.Background(), vdDan(time.March, 10), novaOkolinaPrijava(t)
	o.naDan(dan)
	unos := vdUnos("prvi")
	unos.Zatekao = &time.Time{}
	if _, err := o.vs.Spremi(ctx, o.pero, dan, unos, false); err != nil {
		t.Fatal(err)
	}
	for _, predaj := range []bool{false, true} {
		if _, err := o.vs.Spremi(ctx, o.pero, dan, vdUnosZatekao("drugi", &time.Time{}), predaj); err == nil || !strings.Contains(err.Error(), "drukčiji tekst") {
			t.Errorf("predaja %v iz starijeg obrasca: %v", predaj, err)
		}
	}
	napisano := o.vdListIzBaze(t, o.pero, dan).NapisanoAt
	if _, err := o.vs.Spremi(ctx, o.pero, dan, vdUnosZatekao(novijiTekst, napisano), true); err != nil {
		t.Fatal(err)
	}
	o.provjeriNovijiTekst(t, dan, 0, 0)
}

func vdUnosZatekao(opis string, zatekao *time.Time) UnosLista {
	unos := vdUnos(opis)
	unos.Zatekao = zatekao
	return unos
}
