package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Dvije osobe istodobno uređuju isto dnevno izvješće ili otvore prazan obrazac
// za isti dan; ista osoba sprema dvaput zaredom; izvješće predano u međuvremenu
// zadržava dosadašnju poruku ErrPredanoMijenjaAutor.
func TestIstodobnoSpremanjeDnevnogIzvjesca(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	dan := time.Now().In(models.Zagreb).Truncate(24 * time.Hour)
	drugi := &models.User{ID: uuid.New(), Username: "dmarkic", FullName: "Darko Markić", IsActive: true}
	p, bp := "P", 1
	zamjenik := &models.UserPermissions{
		User: models.User{
			ID: drugi.ID, FullName: drugi.FullName, IsActive: true,
			Duties: []models.Duty{{Role: models.RoleSectionDeputy, ScopeType: models.ScopeSection, SectorID: &p, AreaID: &bp, SectionCodes: o.d111.Code, IsActive: true}},
		},
	}

	// 1. Obje osobe otvore prazan obrazac za isti dan
	nula := time.Time{}
	prvo := &models.DnevnoIzvjesce{
		SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: models.IzvjesceSadrzaj{Pregled: "Prvi upis"}, ZatekaoVerziju: &nula,
	}
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, prvo); err != nil {
		t.Fatal(err)
	}

	nula2 := time.Time{}
	drugo := &models.DnevnoIzvjesce{
		SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: models.IzvjesceSadrzaj{Pregled: "Drugi upis"}, ZatekaoVerziju: &nula2,
	}
	var sukob *repository.ErrIzvjescePromijenjeno
	if err := o.svc.Spremi(ctx, drugi, zamjenik, o.d111, drugo); !errors.As(err, &sukob) || sukob.ID != prvo.ID || !strings.Contains(err.Error(), "već postoji") || !strings.Contains(err.Error(), o.pero.FullName) {
		t.Fatalf("sukob praznog obrasca: %v", err)
	}

	// Dvostruki klik na prazan obrazac s istim sadržajem prolazi
	nula3 := time.Time{}
	istoPrazno := &models.DnevnoIzvjesce{
		SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: prvo.Sadrzaj, ZatekaoVerziju: &nula3,
	}
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, istoPrazno); err != nil || istoPrazno.ID != prvo.ID {
		t.Fatalf("dvostruko slanje praznog obrasca istog sadržaja: %v (%s)", err, istoPrazno.ID)
	}

	// 2. Ista osoba spremi dvaput zaredom (drugi put mora proći)
	prvo.Sadrzaj.Pregled = "Prva dopuna"
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, prvo); err != nil {
		t.Fatalf("drugo uzastopno spremanje: %v", err)
	}
	staraVerzija := *prvo.ZatekaoVerziju

	// 3. Druga osoba uređuje s istom bazom, prva u međuvremenu spremi promjenu
	prvo.Sadrzaj.Pregled = "Druga dopuna"
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, prvo); err != nil {
		t.Fatal(err)
	}
	tudje := &models.DnevnoIzvjesce{
		ID: prvo.ID, SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: models.IzvjesceSadrzaj{Pregled: "Zastarjeli upis"}, ZatekaoVerziju: &staraVerzija,
	}
	if err := o.svc.Spremi(ctx, drugi, zamjenik, o.d111, tudje); !errors.As(err, &sukob) || !strings.Contains(err.Error(), "u međuvremenu promijenjeno") {
		t.Fatalf("očekivan sukob uređivanja: %v", err)
	}

	// Ponovljeno slanje identičnog sadržaja sa starom verzijom (dvoklik) prolazi
	dvoklik := &models.DnevnoIzvjesce{
		ID: prvo.ID, SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: prvo.Sadrzaj, ZatekaoVerziju: &staraVerzija,
	}
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, dvoklik); err != nil {
		t.Fatalf("dvoklik s istim sadržajem: %v", err)
	}

	// 4. Izvješće u međuvremenu predano: drugi rukovoditelj zadržava ErrPredanoMijenjaAutor
	if err := o.svc.Predaj(ctx, o.pero, o.upravaP, o.d111, prvo.ID); err != nil {
		t.Fatal(err)
	}
	if err := o.svc.Spremi(ctx, drugi, zamjenik, o.d111, tudje); !errors.Is(err, ErrPredanoMijenjaAutor) {
		t.Fatalf("nakon predaje očekivan ErrPredanoMijenjaAutor, dobiveno: %v", err)
	}
	nula4 := time.Time{}
	praznoPoslijePredaje := &models.DnevnoIzvjesce{
		SectionCode: o.d111.Code, Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: models.IzvjesceSadrzaj{Pregled: "Kasni prazni"}, ZatekaoVerziju: &nula4,
	}
	if err := o.svc.Spremi(ctx, drugi, zamjenik, o.d111, praznoPoslijePredaje); !errors.Is(err, ErrPredanoMijenjaAutor) {
		t.Fatalf("prazni obrazac nakon predaje očekivan ErrPredanoMijenjaAutor, dobiveno: %v", err)
	}

	// Autor spremi predano bez izmjene pa s izmjenom: ZatekaoVerziju ostaje svjež
	predano, err := o.svc.Get(ctx, prvo.ID)
	if err != nil {
		t.Fatal(err)
	}
	vPred := predano.UpdatedAt
	predano.ZatekaoVerziju = &vPred
	if err := o.svc.Spremi(ctx, o.pero, o.upravaP, o.d111, predano); err != nil {
		t.Fatalf("spremanje predanog bez izmjene: %v", err)
	}
}

// Istodobno spremanje sektorskog izvješća: prazan obrazac, dvaput zaredom i
// istodobno uređivanje.
func TestIstodobnoSpremanjeSektorskogIzvjesca(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	dan := time.Now().In(models.Zagreb).Truncate(24 * time.Hour)

	nula := time.Time{}
	prvo := &models.SektorskoIzvjesce{
		Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Prva napomena"}, ZatekaoVerziju: &nula,
	}
	if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, prvo, nil, nil); err != nil {
		t.Fatal(err)
	}

	// Druga osoba otvori prazan obrazac za isti dan
	nula2 := time.Time{}
	drugo := &models.SektorskoIzvjesce{
		Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Druga napomena"}, ZatekaoVerziju: &nula2,
	}
	var sukob *repository.ErrIzvjescePromijenjeno
	if err := o.svc.SpremiSektorsko(ctx, o.urednik, o.upravaP, drugo, nil, nil); !errors.As(err, &sukob) || sukob.ID != prvo.ID || !strings.Contains(err.Error(), "već postoji") {
		t.Fatalf("sukob praznog sektorskog: %v", err)
	}

	// Dvoklik istog sadržaja na prazan obrazac prolazi
	nula3 := time.Time{}
	istoPrazno := &models.SektorskoIzvjesce{
		Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Prva napomena"}, ZatekaoVerziju: &nula3,
	}
	if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, istoPrazno, nil, nil); err != nil || istoPrazno.ID != prvo.ID {
		t.Fatalf("dvoklik praznog sektorskog: %v", err)
	}

	// Ista osoba spremi dvaput zaredom
	stara := *prvo.ZatekaoVerziju
	prvo.Sadrzaj.Napomena = "Dopuna 1"
	if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, prvo, nil, nil); err != nil {
		t.Fatalf("drugo uzastopno spremanje sektorskog: %v", err)
	}

	// Stari obrazac druge osobe dobiva sukob
	zastarjelo := &models.SektorskoIzvjesce{
		ID: prvo.ID, Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Stara izmjena"}, ZatekaoVerziju: &stara,
	}
	if err := o.svc.SpremiSektorsko(ctx, o.urednik, o.upravaP, zastarjelo, nil, nil); !errors.As(err, &sukob) {
		t.Fatalf("sukob uređivanja sektorskog: %v", err)
	}

	// Dvoklik identičnog sadržaja sa starom verzijom prolazi
	dvoklik := &models.SektorskoIzvjesce{
		ID: prvo.ID, Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Dopuna 1"}, ZatekaoVerziju: &stara,
	}
	if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, dvoklik, nil, nil); err != nil {
		t.Fatalf("dvoklik uređivanja sektorskog: %v", err)
	}

	// Predano sektorsko bez izmjene osvježava ZatekaoVerziju
	if err := o.svc.PredajSektorsko(ctx, o.pero, o.upravaP, prvo.ID); err != nil {
		t.Fatal(err)
	}
	predano, err := o.svc.GetSektorsko(ctx, prvo.ID)
	if err != nil {
		t.Fatal(err)
	}
	vp := predano.UpdatedAt
	predano.ZatekaoVerziju = &vp
	if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, predano, nil, nil); err != nil {
		t.Fatalf("spremanje predanog sektorskog bez izmjene: %v", err)
	}

	// Kvar čitanja postojećeg izvješća u ucitajZaIzmjenu i ucitajSektorskoZaIzmjenu
	otkazan, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := o.svc.ucitajZaIzmjenu(otkazan, o.pero, o.upravaP, o.d111, &models.DnevnoIzvjesce{ID: "x"}); err == nil {
		t.Error("očekivana greška u ucitajZaIzmjenu")
	}
	if _, _, err := o.svc.ucitajSektorskoZaIzmjenu(otkazan, o.pero, &models.SektorskoIzvjesce{ID: "x", Sektor: "P"}, nil); err == nil {
		t.Error("očekivana greška u ucitajSektorskoZaIzmjenu")
	}
}
