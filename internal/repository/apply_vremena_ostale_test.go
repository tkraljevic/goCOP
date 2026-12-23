package repository

import (
	"database/sql"
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Verzija s nemogućim vremenom u sadržaju ne odlučuje ni o zapisu na koji
// djeluje posredno: o ovjeri akta, drugom predanom listu, obrisanom
// roditelju i letvi pod drugom oznakom.

// neispravnogSadrzaja je verzija kojoj su sva vremena u sadržaju nemoguća
func neispravnogSadrzaja(t *testing.T, v ledger.Version) ledger.Version {
	t.Helper()
	var n int
	if v.Payload, n = sNemogucimVremenima(t, v.Payload); n == 0 {
		t.Fatalf("u sadržaju nema vremena: %s", v.Payload)
	}
	return v
}

// Ovjeren akt ostaje kakav jest uz starije brisanje iste ovjere koje nosi
// poništenje ili zamjenu skena s nemogućim vremenom, kojim god redom stignu;
// poništenje s ispravnim vremenom i dalje vrijedi.
func TestAktOstajeUzBrisanjeSNemogucimVremenom(t *testing.T) {
	pravi, _ := ovjerenAktIDrugaOznaka(t)
	a := *teret[models.Akt](t, pravi.Payload)
	a.OvjeraKod = "KOD-1"
	pravi = verzijaZa(t, EntityAkti, a.ID, vid(9), a)
	ponisten, zamijenjen := a, a
	ponisten.Storno = &models.StornoAkta{Ponistio: "Ana Anić", PonistenoAt: vrijemePunila, Razlog: "krivo izdan"}
	zamijenjen.ZamjeneSkena = []models.ZamjenaSkena{{StariSazetak: "aa", NoviSazetak: "bb", Zamijenio: "Ivo Ivić", ZamijenjenoAt: vrijemePunila}}
	for ime, x := range map[string]struct {
		akt      models.Akt
		ispravno bool
	}{"poništenje": {ponisten, false}, "zamjena skena": {zamijenjen, false}, "ispravno poništenje": {ponisten, true}} {
		brisanje := spomenikOd(verzijaZa(t, EntityAkti, a.ID, vid(5), x.akt))
		if !x.ispravno {
			brisanje = neispravnogSadrzaja(t, brisanje)
		}
		for red, paketi := range map[string][][]ledger.Version{
			"ovjera prva":    {{pravi}, {brisanje}},
			"brisanje prvo":  {{brisanje}, {pravi}},
			"jednim paketom": {{brisanje, pravi}},
		} {
			t.Run(ime+", "+red, func(t *testing.T) {
				baza, repo := bazaAkata(t)
				c := &cvor{db: baza, rec: repo.rec}
				provjeri := func(kad string) {
					t.Helper()
					ostajeOvjeren(t, repo, kad)
					if y, err := repo.GetAkt(ctxRaz, a.ID); err != nil || y != nil && (y.Storniran() != x.ispravno || len(y.ZamjeneSkena) != 0) {
						t.Errorf("%s: poništen %v, zamjena skena %d (%v)", kad, y.Storniran(), len(y.ZamjeneSkena), err)
					}
				}
				for _, p := range paketi {
					primi(t, c, p)
				}
				provjeri("nakon primanja")
				_, err := ReplaySurface(ctxRaz, baza, repo.rec)
				nuzno(t, err)
				provjeri("nakon obnove površine")
			})
		}
	}
}

// Drugi predani list istog dana i njegov izvornik ostaju na površini kad pod
// njegovom oznakom stignu verzije s nemogućim vremenom, i kad su stigle
// prije lista. Upis na taj list i dalje ide u zapis prvog.
func TestDrugiPredaniListUzNemoguceVrijeme(t *testing.T) {
	spremisteZaProbu(t)
	a, b := noviCvor(t, "posluzitelj"), noviCvor(t, "laptop")
	x := models.IDListaVodocuvara(ivoIvic, danIve)
	predajIvu(t, a, "predan na poslužitelju")
	izvornikIve(t, a, x, "%PDF poslužitelj")
	drugi := predajIvu(t, b, "predan na laptopu")
	izvornikIve(t, b, x, "%PDF laptop")
	y := models.IDDvostrukogLista(x, *drugi.PredanoAt)
	kriv := *drugi
	kriv.ID, kriv.Opis = y, "s nemogućim vremenom"
	neispravne := []ledger.Version{
		neispravnogSadrzaja(t, verzijaZa(t, EntityVodocuvarski, y, noviVid(t), kriv)),
		neispravnogSadrzaja(t, verzijaZa(t, EntityVodocuvarskiIzvornici, y, noviVid(t), models.IzvornikLista{ListID: y, Otisak: "o", UpdatedAt: vrijemePunila, PredanoAt: drugi.PredanoAt})),
	}
	primi(t, a, neispravne) // prije drugog lista
	razmijeniSve(t, a, b)
	primi(t, b, neispravne) // nakon njega
	provjeri := func(kad string, ovjeren bool) {
		t.Helper()
		for _, n := range []*cvor{a, b} {
			prvi, dvojnik := listoviPoOznaci(t, n, x, y)
			if prvi.Opis != "predan na poslužitelju" || dvojnik.Opis != "predan na laptopu" || dvojnik.Potvrden() != ovjeren {
				t.Errorf("%s, čvor %s: prvi %+v\ndrugi %+v", kad, n.ime, prvi, dvojnik)
			}
			if p, d := pdfIve(t, n, x), pdfIve(t, n, y); p != "%PDF poslužitelj" || d != "%PDF laptop" {
				t.Errorf("%s, čvor %s: izvornici %q, %q", kad, n.ime, p, d)
			}
		}
	}
	provjeri("nakon razmjene", false)
	for _, n := range []*cvor{a, b} {
		_, err := ReplaySurface(ctxRaz, n.db, n.rec)
		nuzno(t, err)
	}
	provjeri("nakon obnove površine", false)
	ovjeriIvu(t, a, y)
	if n := brojRedaka(t, a.db, `SELECT COUNT(*) FROM record_versions WHERE entity = 'vodocuvarski_listovi' AND entity_id = '`+y+`'`); n != 1 {
		t.Errorf("pod oznakom drugog lista %d verzija, očekivana samo neispravna", n)
	}
	razmijeniSve(t, a, b)
	provjeri("nakon ovjere", true)
}

// Je li zapis obrisan kaže zadnja verzija koja ide na površinu.
func TestZapisObrisanUzNemoguceVrijeme(t *testing.T) {
	c := noviCvor(t, "ured")
	akt := models.Akt{ID: "akt-1", Vrijedi: vrijemePunila}
	ziva := verzijaZa(t, EntityAkti, akt.ID, noviVid(t), akt)
	brisanje := spomenikOd(verzijaZa(t, EntityAkti, akt.ID, noviVid(t), akt))
	izravnoUKnjigu(t, c.db, ziva, brisanje, neispravnogSadrzaja(t, verzijaZa(t, EntityAkti, akt.ID, noviVid(t), akt)),
		neispravnogSadrzaja(t, verzijaZa(t, EntityAkti, "samo-neispravna", noviVid(t), akt)))
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		for id, treba := range map[string]bool{akt.ID: true, "samo-neispravna": false} {
			if obrisan, err := zapisObrisan(ctxRaz, tx, EntityAkti, id); err != nil || obrisan != treba {
				t.Errorf("%s: obrisan %v (%v), očekivano %v", id, obrisan, err, treba)
			}
		}
		return nil
	}))
}

// Starija verzija letve pod drugom oznakom zaostaje samo za novijom koja ide
// na površinu.
func TestLetvaZaVerzijuUzNemoguceVrijeme(t *testing.T) {
	c := noviCvor(t, "ured")
	letva := osnovaLetva.String()
	sadrzaj := map[string]any{"id": letva, "code": "proba-letva", "created_at": vrijemePunila}
	const bezLetve = "01900000-0000-7000-8000-00000000b002"
	preskace := func(treba bool) {
		t.Helper()
		nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
			cilj, preskoci, err := letvaZaVerziju(ctxRaz, tx, ledger.Version{VersionID: vid(5)}, bezLetve, "proba-letva")
			if err != nil || cilj != letva || preskoci != treba {
				t.Errorf("letva %q, preskoči %v (%v), očekivano %v", cilj, preskoci, err, treba)
			}
			return nil
		}))
	}
	izravnoUKnjigu(t, c.db, neispravnogSadrzaja(t, verzijaZa(t, EntityStations, letva, vid(9), sadrzaj)))
	preskace(false)
	drugaSifra := verzijaZa(t, EntityStations, letva, vid(8), map[string]any{"id": letva, "code": "promijenjena", "created_at": vrijemePunila})
	izravnoUKnjigu(t, c.db, drugaSifra)
	preskace(true)
	_, err := c.db.Exec(`DELETE FROM record_versions WHERE version_id = ?`, drugaSifra.VersionID)
	nuzno(t, err)
	preskace(false)
	izravnoUKnjigu(t, c.db, verzijaZa(t, EntityStations, bezLetve, vid(7), map[string]any{"id": bezLetve, "code": "proba-letva", "created_at": vrijemePunila}))
	preskace(true)
}

// Zadnja verzija za površinu je zadnja koja na nju ide: verzija s nemogućim
// vremenom iza nje se ne broji, a kad ispravne nema, nije nijedna
func TestZadnjaZaPovrsinu(t *testing.T) {
	c := noviCvor(t, "laptop")
	pravi, _ := ovjerenAktIDrugaOznaka(t)
	a := *teret[models.Akt](t, pravi.Payload)
	starija, vazeca := verzijaZa(t, EntityAkti, a.ID, vid(1), a), verzijaZa(t, EntityAkti, a.ID, vid(2), a)
	losa := neispravnogSadrzaja(t, verzijaZa(t, EntityAkti, a.ID, vid(3), a))
	provjeri := func(v ledger.Version, zelim bool) {
		t.Helper()
		if zadnja, err := ZadnjaZaPovrsinu(ctxRaz, c.rec, v); err != nil || zadnja != zelim {
			t.Errorf("%s: %v, očekivano %v (%v)", v.VersionID, zadnja, zelim, err)
		}
	}
	primi(t, c, []ledger.Version{losa})
	provjeri(losa, false)
	primi(t, c, []ledger.Version{starija, vazeca})
	provjeri(starija, false)
	provjeri(vazeca, true)
	provjeri(losa, false)
	nuzno(t, c.db.Close())
	if _, err := ZadnjaZaPovrsinu(ctxRaz, c.rec, vazeca); err == nil {
		t.Error("zatvorena baza ne javlja grešku")
	}
}

// Letva ostaje na zadnjoj ispravnoj verziji kad joj je neispravna pod oznakom
// koja je na površini, a novija ispravna pod drugom oznakom iste šifre, kojim
// god redom stignu i nakon ponovnog pokretanja.
func TestLetvaPodDvijeOznakeUzNemoguceVrijeme(t *testing.T) {
	const prva, druga = "01900000-0000-7000-8000-00000000b001", "01900000-0000-7000-8000-00000000b002"
	verzija := func(id, versionID, naziv string) ledger.Version {
		return verzijaZa(t, EntityStations, id, versionID, map[string]any{"id": id, "code": "nova-letva", "name": naziv, "created_at": vrijemePunila})
	}
	starija, novija := verzija(prva, vid(1), "starija"), verzija(druga, vid(2), "novija")
	losa := neispravnogSadrzaja(t, verzija(prva, vid(3), "neispravna"))
	for ime, red := range map[string][]ledger.Version{
		"redom":             {starija, novija, losa},
		"neispravna prije":  {starija, losa, novija},
		"starija zadnja":    {novija, losa, starija},
		"neispravna prva":   {losa, starija, novija},
		"novija pa starija": {losa, novija, starija},
	} {
		t.Run(ime, func(t *testing.T) {
			c := noviCvor(t, "ured")
			for _, v := range red {
				primi(t, c, []ledger.Version{v})
			}
			for _, kad := range []string{"nakon primanja", "nakon obnove"} {
				if id, naziv := letvaPoSifri(t, c, "nova-letva"); naziv != "novija" {
					t.Errorf("%s: letva %s je %q", kad, id, naziv)
				}
				_, err := ReplaySurface(ctxRaz, c.db, c.rec)
				nuzno(t, err)
			}
		})
	}
}

// Starija verzija koja stigne kasno ne vraća letvu unatrag kad je novija pod
// drugom oznakom iste šifre, ni kad je letva pod njom otad obrisana. Promjena
// šifre ide na površinu i kad je staru šifru poslije preuzela druga letva.
func TestKasnaVerzijaLetvePodIstomOznakom(t *testing.T) {
	const prva, druga = "01900000-0000-7000-8000-00000000b001", "01900000-0000-7000-8000-00000000b002"
	verzija := func(id, versionID, sifra, naziv string) ledger.Version {
		return verzijaZa(t, EntityStations, id, versionID, map[string]any{"id": id, "code": sifra, "name": naziv, "created_at": vrijemePunila})
	}
	c := noviCvor(t, "ured")
	primi(t, c, []ledger.Version{verzija(prva, vid(1), "nova-letva", "prva")})
	primi(t, c, []ledger.Version{verzija(druga, vid(4), "nova-letva", "zadnja")})
	primi(t, c, []ledger.Version{verzija(prva, vid(2), "nova-letva", "kasna")})
	if id, naziv := letvaPoSifri(t, c, "nova-letva"); id != prva || naziv != "zadnja" {
		t.Errorf("nakon kasne verzije letva %s je %q", id, naziv)
	}
	primi(t, c, []ledger.Version{spomenikOd(verzija(druga, vid(5), "nova-letva", "zadnja"))})
	primi(t, c, []ledger.Version{verzija(prva, vid(3), "nova-letva", "kasna")})
	if id, naziv := letvaPoSifri(t, c, "nova-letva"); id != "" {
		t.Errorf("obrisana letva se vratila: %s %q", id, naziv)
	}

	c = noviCvor(t, "teren")
	primi(t, c, []ledger.Version{verzija(prva, vid(1), "stara-sifra", "prva")})
	primi(t, c, []ledger.Version{verzija(prva, vid(2), "druga-sifra", "prva"), verzija(druga, vid(3), "stara-sifra", "druga")})
	for sifra, treba := range map[string]string{"druga-sifra": prva, "stara-sifra": druga} {
		if id, _ := letvaPoSifri(t, c, sifra); id != treba {
			t.Errorf("šifra %s je na letvi %q, očekivano %s", sifra, id, treba)
		}
	}
}

// List s nečitljivim vremenom, koji je na površinu stavio stariji program,
// miče se kad u knjizi nema nijedne ispravne verzije; čitljiv ostaje.
func TestNecitljivListSePovrsineMice(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewVodocuvarRepository(c.db, c.rec)
	upisi := func(stupac string) string {
		t.Helper()
		v := vrijemePunila
		l := models.VodocuvarskiList{ID: noviVid(t), UserID: "osoba-1", Datum: v, NapisanoAt: &v, PredanoAt: &v, PotvrdenoAt: &v, CreatedAt: v, UpdatedAt: v}
		izravnoUKnjigu(t, c.db, neispravnogSadrzaja(t, verzijaZa(t, EntityVodocuvarski, l.ID, noviVid(t), l)))
		_, err := c.db.Exec(vodocuvarskiUpsert, vodocuvarskiArgs(&l)...)
		nuzno(t, err)
		if stupac != "" {
			_, err = c.db.Exec(`UPDATE vodocuvarski_listovi SET `+stupac+` = '12026-03-14 10:00:00 +0000 UTC' WHERE id = ?`, l.ID)
			nuzno(t, err)
		}
		return l.ID
	}
	citljiv := upisi("")
	necitljivi := map[string]string{}
	for _, stupac := range []string{"datum", "napisano_at", "predano_at", "potvrdeno_at", "created_at", "updated_at"} {
		necitljivi[stupac] = upisi(stupac)
	}
	_, err := ReplaySurface(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	if !imaRedak(t, c, "vodocuvarski_listovi", citljiv) {
		t.Error("čitljiv list je maknut")
	}
	for stupac, id := range necitljivi {
		if imaRedak(t, c, "vodocuvarski_listovi", id) {
			t.Errorf("list s nečitljivim stupcem %s je ostao", stupac)
		}
	}
	if svi, err := repo.List(ctxRaz, FiltarListova{}); err != nil || len(svi) != 1 {
		t.Errorf("popis listova: %d (%v), očekivan jedan", len(svi), err)
	}
}

// Traženje novije verzije letve po šifri ide kazalom: primjena ga zove za
// svaku letvu, a bez kazala svaki put čita sve novije verzije svih letava.
func TestNovijaLetvaPoSifriIdeKazalom(t *testing.T) {
	c := noviCvor(t, "ured")
	var id, roditelj, nista int
	var korak string
	nuzno(t, c.db.QueryRow(`EXPLAIN QUERY PLAN SELECT payload FROM record_versions WHERE `+novijaPoSifri, "nova-letva", vid(1)).Scan(&id, &roditelj, &nista, &korak))
	if !strings.Contains(korak, "USING INDEX idx_versions_sifra_letve (<expr>=? AND version_id>?)") {
		t.Errorf("plan upita: %s", korak)
	}
}
