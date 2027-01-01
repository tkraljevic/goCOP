package repository

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// privremena je privremeno imenovanje u sektoru B, području 16
func privremena(rok *time.Time, sObranom bool, ovisiO *uuid.UUID) *models.Duty {
	sektor, podrucje := "B", 16
	return &models.Duty{UserID: osnovaKorisnik, Title: "Privremeni rukovoditelj dionice", Role: models.RoleSectionLeader,
		ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &podrucje, SectionCodes: osnovaDionica,
		IsTemporary: true, Reason: "nedostaje osoblja", Rok: rok, ExpiresAt: rok, IsticeSObranom: sObranom, OvisiO: ovisiO}
}

// Zadani datum, istek s obranom i ovisnost putuju kroz upis, izmjenu i
// čitanje (jedno zaduženje i popis osobe)
func TestPrivremenaDuznostPoljaUBazi(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	// Rok je 30. 11. iduće godine: popis osobe vraća samo dužnosti koje još
	// nisu istekle, pa bi zakucan datum test srušio čim prođe.
	rok := time.Date(time.Now().Year()+1, 11, 30, 0, 0, 0, 0, time.UTC)
	izvor := uuid.New()
	d := privremena(&rok, true, &izvor)
	nuzno(t, repo.AddDuty(d))

	procitana, err := repo.GetDuty(d.ID)
	nuzno(t, err)
	if procitana.Rok == nil || !procitana.Rok.Equal(rok) || !procitana.IsticeSObranom || procitana.OvisiO == nil || *procitana.OvisiO != izvor {
		t.Fatalf("pročitano: rok %v, s obranom %v, ovisi o %v", procitana.Rok, procitana.IsticeSObranom, procitana.OvisiO)
	}
	osobe, err := repo.GetDutiesForUser(osnovaKorisnik)
	nuzno(t, err)
	if len(osobe) != 1 || osobe[0].Rok == nil || !osobe[0].IsticeSObranom || osobe[0].OvisiO == nil {
		t.Fatalf("popis osobe: %+v", osobe)
	}

	// izmjena: bez datuma, bez obrane i bez ovisnosti
	procitana.Rok, procitana.ExpiresAt, procitana.IsticeSObranom, procitana.OvisiO = nil, nil, false, nil
	nuzno(t, repo.UpdateDuty(procitana))
	poslije, err := repo.GetDuty(d.ID)
	nuzno(t, err)
	if poslije.Rok != nil || poslije.IsticeSObranom || poslije.OvisiO != nil {
		t.Errorf("poslije izmjene: rok %v, s obranom %v, ovisi o %v", poslije.Rok, poslije.IsticeSObranom, poslije.OvisiO)
	}

	// početna dužnost pri otvaranju računa nosi ista polja
	novi := &models.User{Username: "privremeni", PasswordHash: "x", FullName: "Pero Perić", OrgType: models.OrgHrvatskeVode, IsActive: true}
	pocetna := privremena(&rok, true, &izvor)
	nuzno(t, repo.CreateUser(novi, pocetna))
	if p, err := repo.GetDuty(pocetna.ID); err != nil || p.Rok == nil || !p.IsticeSObranom || p.OvisiO == nil {
		t.Errorf("početna dužnost: %+v %v", p, err)
	}
}

// Za preračun isteka: aktivne privremene s istekom ovisnim o obrani ili
// drugoj dužnosti, i već istekle; ne stalne, ne one samo s datumom, ne opozvane
func TestPrivremeneSIstekom(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	jucer := time.Now().Add(-24 * time.Hour)
	izvor := uuid.New()
	sObranom := privremena(nil, true, nil)
	ovisna := privremena(nil, false, &izvor)
	istekla := privremena(&jucer, true, nil)
	samoDatum := privremena(&jucer, false, nil)
	opozvana := privremena(nil, true, nil)
	stalna := privremena(nil, false, nil)
	stalna.IsTemporary = false
	for _, d := range []*models.Duty{sObranom, ovisna, istekla, samoDatum, opozvana, stalna} {
		nuzno(t, repo.AddDuty(d))
	}
	nuzno(t, repo.RevokeDuty(opozvana.ID))

	popis, err := repo.PrivremeneSIstekom()
	nuzno(t, err)
	ima := map[uuid.UUID]bool{}
	for _, d := range popis {
		ima[d.ID] = true
	}
	if len(popis) != 3 || !ima[sObranom.ID] || !ima[ovisna.ID] || !ima[istekla.ID] {
		t.Errorf("popis: %d %v", len(popis), ima)
	}
}

// Upis izračunatog isteka mijenja samo istek na ovom računalu. U knjigu ne ide ništa:
// svako ga računalo računa samo.
func TestPostaviIstek(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	d := privremena(nil, true, nil)
	nuzno(t, repo.AddDuty(d))
	prije := brojVerzijaUKnjizi(t, n)
	kraj := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	nuzno(t, repo.PostaviIstek(d.ID, &kraj))

	p, err := repo.GetDuty(d.ID)
	nuzno(t, err)
	if p.ExpiresAt == nil || !p.ExpiresAt.Equal(kraj) || !p.IsticeSObranom || p.Rok != nil {
		t.Fatalf("poslije upisa isteka: istek %v, s obranom %v, rok %v", p.ExpiresAt, p.IsticeSObranom, p.Rok)
	}

	// poništen prekid obrane vraća imenovanje: istek se briše
	nuzno(t, repo.PostaviIstek(d.ID, nil))
	if p, _ := repo.GetDuty(d.ID); p.ExpiresAt != nil {
		t.Errorf("istek nije obrisan: %v", p.ExpiresAt)
	}
	if n := brojVerzijaUKnjizi(t, n); n != prije {
		t.Errorf("upis isteka je u knjigu dodao %d verzija", n-prije)
	}
}

// bezIzracunatogIsteka iz redaka dužnosti kojoj se istek računa miče istek: dok ga ovo
// računalo ne izračuna, ovisi o tome što je prije bilo na površini. Nikad nije poslije
// zadanog dana.
func bezIzracunatogIsteka[T any](t *testing.T, redci ...map[string]T) {
	t.Helper()
	for _, r := range redci {
		istek, ima := r["expires_at"]
		if rok := fmt.Sprint(r["rok"]); ima && (fmt.Sprint(istek) == "" || fmt.Sprint(istek) > rok) {
			t.Errorf("istek %v je poslije zadanog dana %s", istek, rok)
		}
		delete(r, "expires_at")
	}
}

// Stupac ovisi_o: prazno i neispravno je bez ovisnosti
func TestOvisiOZapis(t *testing.T) {
	id := uuid.New()
	if ovisiOZapis(nil) != "" || ovisiOZapis(&id) != id.String() {
		t.Errorf("zapis: %q %q", ovisiOZapis(nil), ovisiOZapis(&id))
	}
	if ovisiOIzZapisa("") != nil || ovisiOIzZapisa("nije-uuid") != nil {
		t.Errorf("prazno ili neispravno mora biti nil")
	}
	if p := ovisiOIzZapisa(id.String()); p == nil || *p != id {
		t.Errorf("čitanje: %v", p)
	}
}

// Greška baze ne prolazi tiho: zatvorena baza, tablica koje nema i zapis
// koji se ne da pročitati vraćaju grešku, a ne prazan popis ili tihi upis
func TestPrivremeneGreskeBaze(t *testing.T) {
	zatvorena := noviCvor(t, "ured")
	repo := NewUserRepository(zatvorena.db, zatvorena.rec)
	zatvorena.db.Close()
	if _, err := repo.PrivremeneSIstekom(); err == nil {
		t.Errorf("popis iz zatvorene baze bez greške")
	}
	if err := repo.PostaviIstek(uuid.New(), nil); err == nil {
		t.Errorf("upis u zatvorenu bazu bez greške")
	}

	bezTablice := noviCvor(t, "ured")
	repo = NewUserRepository(bezTablice.db, bezTablice.rec)
	if _, err := bezTablice.db.Exec(`ALTER TABLE duties RENAME TO duties_negdje`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PrivremeneSIstekom(); err == nil {
		t.Errorf("popis bez tablice dužnosti bez greške")
	}
	if err := repo.PostaviIstek(uuid.New(), nil); err == nil {
		t.Errorf("upis bez tablice dužnosti bez greške")
	}

	necitljiv := noviCvor(t, "ured")
	repo = NewUserRepository(necitljiv.db, necitljiv.rec)
	d := privremena(nil, true, nil)
	nuzno(t, repo.AddDuty(d))
	if _, err := necitljiv.db.Exec(`UPDATE duties SET created_at = 'nije vrijeme' WHERE id = ?`, d.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PrivremeneSIstekom(); err == nil {
		t.Errorf("necitljiv zapis bez greške")
	}
}
