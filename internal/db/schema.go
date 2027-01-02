package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"gocop/internal/geometrija"
	"gocop/internal/ledger"
)

// InitSchema kreira tablice prilagođene punoj granularnosti sustava obrane od poplava
func InitSchema(database *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS sectors (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			vgo_name TEXT NOT NULL,
			center_cop TEXT NOT NULL,
			address TEXT,
			phone TEXT,
			email TEXT,
			level INTEGER NOT NULL DEFAULT 2
		);`,

		`CREATE TABLE IF NOT EXISTS areas (
			id INTEGER PRIMARY KEY,
			sector_id TEXT NOT NULL REFERENCES sectors(id),
			name TEXT NOT NULL,
			vgi_name TEXT NOT NULL,
			subcenter TEXT,
			contractor_name TEXT,
			direct_to_sector INTEGER NOT NULL DEFAULT 0
		);`,

		// Licencirane firme i gdje rade (sektor ili područje); putuju razmjenom
		`CREATE TABLE IF NOT EXISTS contractors (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			short_name TEXT NOT NULL DEFAULT '',
			oib TEXT NOT NULL DEFAULT '',
			address TEXT NOT NULL DEFAULT '',
			phone TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			contact TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS contractor_assignments (
			id TEXT PRIMARY KEY,
			contractor_id TEXT NOT NULL,
			sector_id TEXT NOT NULL,
			area_id INTEGER NOT NULL DEFAULT 0,
			note TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_contractor_assignments_contractor ON contractor_assignments(contractor_id);`,

		// Plan dežurstava i ulaz za obračun sati: razmak od–do jedne osobe
		// uz dnevnik COP-a. Stupac "do" je rezervirana riječ, pa do_.
		`CREATE TABLE IF NOT EXISTS dezurstva (
			id TEXT PRIMARY KEY,
			journal_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			user_name TEXT NOT NULL DEFAULT '',
			od DATETIME NOT NULL,
			do_ DATETIME NOT NULL,
			podrucje INTEGER,
			opis TEXT NOT NULL DEFAULT '',
			mjesto TEXT NOT NULL DEFAULT '',
			napomena TEXT NOT NULL DEFAULT '',
			potvrdio TEXT NOT NULL DEFAULT '',
			potvrdeno_at DATETIME,
			created_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_dezurstva_journal ON dezurstva(journal_id, od);`,

		// Postavke obračuna sati: blagdani kao pravila i koeficijenti po
		// mjestu i razredu. Podatak organizacije, ne pravilo programa.
		`CREATE TABLE IF NOT EXISTS blagdani (
			id TEXT PRIMARY KEY,
			naziv TEXT NOT NULL,
			vrsta TEXT NOT NULL,
			mjesec INTEGER NOT NULL DEFAULT 0,
			dan INTEGER NOT NULL DEFAULT 0,
			pomak INTEGER NOT NULL DEFAULT 0,
			datum TEXT NOT NULL DEFAULT '',
			od_godine INTEGER NOT NULL DEFAULT 0,
			do_godine INTEGER NOT NULL DEFAULT 0,
			updated_at DATETIME NOT NULL
		);`,
		// Dnevna izvješća rukovoditelja dionica: zaglavlje u stupcima, obrazac
		// u JSON-u — propisan je i mijenja se cijeli. Jedno po dionici i danu.
		`CREATE TABLE IF NOT EXISTS dnevna_izvjesca (
			id TEXT PRIMARY KEY,
			journal_id TEXT NOT NULL DEFAULT '',
			section_code TEXT NOT NULL,
			dan TEXT NOT NULL,
			stadij TEXT NOT NULL DEFAULT '',
			sadrzaj TEXT NOT NULL DEFAULT '{}',
			izradio_id TEXT NOT NULL DEFAULT '',
			izradio TEXT NOT NULL DEFAULT '',
			izradeno_at DATETIME NOT NULL,
			predano_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_dnevna_izvjesca_dan ON dnevna_izvjesca(section_code, dan);`,
		`CREATE INDEX IF NOT EXISTS idx_dnevna_izvjesca_journal ON dnevna_izvjesca(journal_id, dan);`,
		`CREATE TABLE IF NOT EXISTS sektorska_izvjesca (
			id TEXT PRIMARY KEY,
			journal_id TEXT NOT NULL DEFAULT '',
			sektor TEXT NOT NULL,
			dan TEXT NOT NULL,
			sadrzaj TEXT NOT NULL DEFAULT '{}',
			izradio_id TEXT NOT NULL DEFAULT '',
			izradio TEXT NOT NULL DEFAULT '',
			izradeno_at DATETIME NOT NULL,
			predano_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_sektorska_izvjesca_dan ON sektorska_izvjesca(sektor, dan);`,
		// Materijalno-tehnička sredstva: katalog vrsta, skladišta, promet i
		// godišnji popis. Količine se ne drže kao broj nego se zbrajaju iz
		// prometa, pa tablica stanja namjerno ne postoji.
		`CREATE TABLE IF NOT EXISTS mts_vrste (
			id TEXT PRIMARY KEY,
			grupa TEXT NOT NULL,
			redoslijed INTEGER NOT NULL DEFAULT 0,
			naziv TEXT NOT NULL,
			jedinica TEXT NOT NULL DEFAULT 'kom',
			oblici TEXT NOT NULL DEFAULT '[]',
			aktivna INTEGER NOT NULL DEFAULT 1,
			napomena TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS mts_skladista (
			id TEXT PRIMARY KEY,
			sektor TEXT NOT NULL,
			area_id INTEGER NOT NULL DEFAULT 0,
			naziv TEXT NOT NULL,
			kratko_ime TEXT NOT NULL DEFAULT '',
			adresa TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			contractor_id TEXT NOT NULL DEFAULT '',
			centralno INTEGER NOT NULL DEFAULT 0,
			aktivno INTEGER NOT NULL DEFAULT 1,
			napomena TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_mts_skladista_sektor ON mts_skladista(sektor, area_id);`,
		`CREATE TABLE IF NOT EXISTS mts_promet (
			id TEXT PRIMARY KEY,
			datum TEXT NOT NULL,
			vrsta_id TEXT NOT NULL,
			oblik TEXT NOT NULL DEFAULT '',
			kolicina REAL NOT NULL,
			vrsta TEXT NOT NULL,
			sektor TEXT NOT NULL DEFAULT '',
			skladiste_id TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			section_code TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			mjesto TEXT NOT NULL DEFAULT '',
			prema_skladiste_id TEXT NOT NULL DEFAULT '',
			prema_area_id INTEGER NOT NULL DEFAULT 0,
			prema_section_code TEXT NOT NULL DEFAULT '',
			prema_structure_id TEXT NOT NULL DEFAULT '',
			prema_mjesto TEXT NOT NULL DEFAULT '',
			veza_id TEXT NOT NULL DEFAULT '',
			journal_id TEXT NOT NULL DEFAULT '',
			popis_id TEXT NOT NULL DEFAULT '',
			nalozio TEXT NOT NULL DEFAULT '',
			preuzeo TEXT NOT NULL DEFAULT '',
			dokument TEXT NOT NULL DEFAULT '',
			user_id TEXT NOT NULL DEFAULT '',
			user_name TEXT NOT NULL DEFAULT '',
			napomena TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_mts_promet_skladiste ON mts_promet(skladiste_id, vrsta_id, oblik);`,
		`CREATE INDEX IF NOT EXISTS idx_mts_promet_teren ON mts_promet(journal_id, area_id, section_code, vrsta_id);`,
		`CREATE INDEX IF NOT EXISTS idx_mts_promet_datum ON mts_promet(datum);`,
		// zid događanja traži par poteza za svaki ulaz prijenosa
		`CREATE INDEX IF NOT EXISTS idx_mts_promet_veza ON mts_promet(veza_id);`,
		`CREATE TABLE IF NOT EXISTS mts_popisi (
			id TEXT PRIMARY KEY,
			skladiste_id TEXT NOT NULL,
			sektor TEXT NOT NULL,
			dan TEXT NOT NULL,
			godina INTEGER NOT NULL,
			stavke TEXT NOT NULL DEFAULT '[]',
			izradio_id TEXT NOT NULL DEFAULT '',
			izradio TEXT NOT NULL DEFAULT '',
			izradeno_at DATETIME NOT NULL,
			zakljuceno_at DATETIME,
			napomena TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_mts_popisi_dan ON mts_popisi(skladiste_id, dan);`,
		`CREATE TABLE IF NOT EXISTS mts_potrebe (
			id TEXT PRIMARY KEY,
			skladiste_id TEXT NOT NULL,
			godina INTEGER NOT NULL,
			vrsta_id TEXT NOT NULL,
			kolicina REAL NOT NULL DEFAULT 0,
			napomena TEXT NOT NULL DEFAULT '',
			user_name TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		// Akti: rješenja i obavijesti o uspostavi ili prekidu stupnja obrane.
		// Nacrt pa ovjera; ovjeren se ne mijenja. Dionice i primatelji su JSON,
		// jer se čitaju samo s aktom, a broj im je malen.
		`CREATE TABLE IF NOT EXISTS akti (
			id TEXT PRIMARY KEY,
			sektor TEXT NOT NULL,
			area_id INTEGER NOT NULL DEFAULT 0,
			broj INTEGER NOT NULL DEFAULT 0,
			godina INTEGER NOT NULL DEFAULT 0,
			radnja TEXT NOT NULL,
			stupanj TEXT NOT NULL,
			station_id TEXT NOT NULL DEFAULT '',
			station_name TEXT NOT NULL DEFAULT '',
			watercourse TEXT NOT NULL DEFAULT '',
			vodostaj_cm INTEGER,
			vodostaj_kad DATETIME,
			tendencija TEXT NOT NULL DEFAULT '',
			prognoza TEXT NOT NULL DEFAULT '',
			uvod TEXT NOT NULL DEFAULT '',
			zavrsno TEXT NOT NULL DEFAULT '',
			poveznice TEXT NOT NULL DEFAULT '',
			prekida_akt_id TEXT NOT NULL DEFAULT '',
			rucno TEXT NOT NULL DEFAULT '',
			izvan_snage TEXT NOT NULL DEFAULT '',
			dionice TEXT NOT NULL DEFAULT '[]',
			vrijedi DATETIME NOT NULL,
			napomena TEXT NOT NULL DEFAULT '',
			potpisnik TEXT NOT NULL DEFAULT '',
			primatelji TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL DEFAULT 'NACRT',
			izradio_id TEXT NOT NULL DEFAULT '',
			izradio TEXT NOT NULL DEFAULT '',
			izradeno_at DATETIME NOT NULL,
			ovjerio_id TEXT NOT NULL DEFAULT '',
			ovjerio TEXT NOT NULL DEFAULT '',
			ovjereno_at DATETIME,
			ovjera_kod TEXT NOT NULL DEFAULT '',
			u_zamjeni INTEGER NOT NULL DEFAULT 0,
			potpis TEXT NOT NULL DEFAULT '',
			kljuc_cvora TEXT NOT NULL DEFAULT '',
			cvor TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_akti_sektor_vrijedi ON akti(sektor, vrijedi DESC);`,
		// Brojač akata ovog čvora: zadnji redni broj koji je čvor dao u
		// godini po sektoru. Ne putuje razmjenom i ne pada kad se akt
		// trajno obriše, pa čvor isti broj ne daje dvaput (Odluke
		// (8. 10. 2026.), pitanje 4).
		// Rješenja sukoba oznaka: dva ovjerena akta iste oznake (u pravilu s
		// dva čvora) i napomena Voditelja Centra obrane od poplava ili
		// zamjenika kako je sukob riješen. Zaseban zapis s verzijom u knjizi,
		// da rješenje ne prepisuje akte (Odluke (8. 10. 2026.), pitanje 4).
		`CREATE TABLE IF NOT EXISTS akti_rjesenja_oznaka (
			id TEXT PRIMARY KEY,
			sektor TEXT NOT NULL,
			oznaka TEXT NOT NULL DEFAULT '',
			akti TEXT NOT NULL DEFAULT '[]',
			napomena TEXT NOT NULL DEFAULT '',
			rijesio_id TEXT NOT NULL DEFAULT '',
			rijesio TEXT NOT NULL DEFAULT '',
			kad DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS akti_brojac (
			sektor TEXT NOT NULL,
			godina INTEGER NOT NULL,
			zadnji INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (sektor, godina)
		);`,
		// Službe uz županije i gradove: civilna zaštita, 112, policija,
		// lučke kapetanije — kontakti koje akti o obrani obavještavaju
		`CREATE TABLE IF NOT EXISTS sluzbe (
			id TEXT PRIMARY KEY,
			county_id INTEGER NOT NULL,
			municipality_id INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL,
			naziv TEXT NOT NULL,
			email TEXT NOT NULL DEFAULT '',
			phone TEXT NOT NULL DEFAULT '',
			napomena TEXT NOT NULL DEFAULT '',
			redoslijed INTEGER NOT NULL DEFAULT 0,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_sluzbe_county ON sluzbe(county_id);`,
		// Propisi iz Narodnih novina i njihove izmjene: cijeli zapis je u
		// stupcu sadrzaj (models.Propis, models.IzmjenaPropisa), a ostali
		// stupci služe popisu i redoslijedu. Adresa nema UNIQUE: primjena
		// zapisa s drugog računala ne smije pasti na sukobu adresa, pa
		// sukob rješava čitanje (najstariji zapis).
		`CREATE TABLE IF NOT EXISTS propisi (
			id TEXT PRIMARY KEY,
			adresa TEXT NOT NULL,
			naziv TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT '',
			skupina TEXT NOT NULL DEFAULT '',
			nn_godina INTEGER NOT NULL DEFAULT 0,
			nn_broj INTEGER NOT NULL DEFAULT 0,
			nn_akt INTEGER NOT NULL DEFAULT 0,
			eli TEXT NOT NULL DEFAULT '',
			datum_objave TEXT NOT NULL DEFAULT '',
			otisak TEXT NOT NULL DEFAULT '',
			sadrzaj TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_propisi_adresa ON propisi(adresa);`,
		`CREATE TABLE IF NOT EXISTS propisi_izmjene (
			id TEXT PRIMARY KEY,
			propis_id TEXT NOT NULL REFERENCES propisi(id) ON DELETE CASCADE,
			nn_godina INTEGER NOT NULL DEFAULT 0,
			nn_broj INTEGER NOT NULL DEFAULT 0,
			nn_akt INTEGER NOT NULL DEFAULT 0,
			datum_objave TEXT NOT NULL DEFAULT '',
			stupa_na_snagu TEXT NOT NULL DEFAULT '',
			otisak TEXT NOT NULL DEFAULT '',
			sadrzaj TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_propisi_izmjene_propis ON propisi_izmjene(propis_id);`,
		// Kazalo dijelova propisa i izmjena za čitanje, pretragu i opseg.
		// Slaže se iz sadržaja zapisa pri svakom upisu i primjeni i ne
		// putuje. Ključ je jedan stupac: oznaka vlasnika, '#', oznaka dijela.
		// izmjena_id je NULL za osnovni tekst propisa.
		`CREATE TABLE IF NOT EXISTS propisi_dijelovi (
			id TEXT PRIMARY KEY,
			propis_id TEXT NOT NULL REFERENCES propisi(id) ON DELETE CASCADE,
			izmjena_id TEXT REFERENCES propisi_izmjene(id) ON DELETE CASCADE,
			oznaka TEXT NOT NULL,
			redni INTEGER NOT NULL,
			vrsta TEXT NOT NULL,
			broj TEXT NOT NULL DEFAULT '',
			naslov TEXT NOT NULL DEFAULT '',
			roditelj TEXT NOT NULL DEFAULT '',
			tekst TEXT NOT NULL DEFAULT '',
			svedeno TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_propisi_dijelovi_propis ON propisi_dijelovi(propis_id, izmjena_id, redni);`,
		// Potvrde članaka: potvrđen tekst jednog dijela propisa nakon jedne
		// izmjene (models.PotvrdaClanka u stupcu sadrzaj). Pročišćeni tekst
		// se ne sprema, nego slaže iz potvrda (propisi.SloziStanje). Potvrda
		// odlazi s propisom i s izmjenom.
		`CREATE TABLE IF NOT EXISTS propisi_potvrde (
			id TEXT PRIMARY KEY,
			propis_id TEXT NOT NULL REFERENCES propisi(id) ON DELETE CASCADE,
			izmjena_id TEXT NOT NULL REFERENCES propisi_izmjene(id) ON DELETE CASCADE,
			oznaka TEXT NOT NULL,
			sadrzaj TEXT NOT NULL,
			potvrdjeno DATETIME NOT NULL,
			created_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_propisi_potvrde_propis ON propisi_potvrde(propis_id);`,
		`CREATE INDEX IF NOT EXISTS idx_propisi_potvrde_izmjena ON propisi_potvrde(izmjena_id, oznaka);`,
		// Dani čija izdanja prognoze ostaju sva i nakon 90 dana, označeni
		// rukom (models.CuvaniDan); putuju razmjenom, a prorjeđivanje ih
		// prepisuje u bazu prognoza
		`CREATE TABLE IF NOT EXISTS cuvani_dani (
			dan TEXT PRIMARY KEY,
			razlog TEXT NOT NULL,
			oznacio TEXT NOT NULL DEFAULT '',
			oznacio_id TEXT NOT NULL DEFAULT '',
			oznaceno DATETIME NOT NULL
		);`,
		// Ručne oznake kvara mjernog uređaja (models.KvarUredjaja); putuju
		// razmjenom, a prepoznavanje kvara (plato) sate pod oznakom daje
		// prognozi kao potvrđen kvar. do_ je prazno dok je uređaj u kvaru.
		`CREATE TABLE IF NOT EXISTS kvarovi_uredjaja (
			id TEXT PRIMARY KEY,
			letva TEXT NOT NULL,
			od DATETIME NOT NULL,
			do_ DATETIME,
			razlog TEXT NOT NULL DEFAULT '',
			oznacio TEXT NOT NULL DEFAULT '',
			oznacio_id TEXT NOT NULL DEFAULT '',
			zatvorio TEXT NOT NULL DEFAULT '',
			zatvorio_id TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_kvarovi_uredjaja_letva ON kvarovi_uredjaja(letva, od);`,
		// Razdoblja u kojima su javna očitanja jedne letve i jednog
		// podrijetla obrisana iz ove baze jer ih drži arhiva vodostaja
		// (ReadingRepository.dopuniIzArhive). Lokalno: ne putuje, svako
		// računalo briše prema svojoj arhivi. Kraj (do_) ne ulazi.
		`CREATE TABLE IF NOT EXISTS zaboravljena_javna (
			station_id TEXT NOT NULL,
			origin TEXT NOT NULL,
			od DATETIME NOT NULL,
			do_ DATETIME NOT NULL,
			PRIMARY KEY (station_id, origin, od)
		) WITHOUT ROWID;`,
		// Uspješna preuzimanja javnih vodostaja na ovom računalu: kad je izvor
		// odgovorio i koje je najnovije očitanje vodostaja dao (zadnje NULL
		// kad nijedno). Po njima se zna je li rupa u očitanjima ispad mjernog
		// uređaja ili prekid preuzimanja ovog računala (Odluke (9. 12.
		// 2026.)). Lokalno: ne putuje razmjenom i ne ide u knjigu; čuva se
		// koliko i javna očitanja (models.DrziPreuzimanjaDana). letva je id
		// postaje.
		`CREATE TABLE IF NOT EXISTS preuzimanja_letve (
			letva TEXT NOT NULL,
			kad DATETIME NOT NULL,
			zadnje DATETIME,
			PRIMARY KEY (letva, kad)
		) WITHOUT ROWID;`,
		// Dan zadnjeg završenog dnevnog posla (svježa arhiva, brisanje
		// starih javnih očitanja, dani događaja), da ga ponovno pokretanje
		// ne zaboravi pa posao ne ponovi isti dan. Lokalno: ne putuje
		// razmjenom, svako računalo radi svoje poslove.
		`CREATE TABLE IF NOT EXISTS dan_posla (
			posao TEXT PRIMARY KEY,
			dan TEXT NOT NULL,
			kad DATETIME NOT NULL
		) WITHOUT ROWID;`,
		// Zapisi kojima se vrijeme nije dalo pročitati, a popravljeni su ili
		// maknuti (repository/popravak_vremena.go): računi, dužnosti i ono što
		// je upisao čovjek. Vidi ih samo globalni administrator na Održavanju
		// baze dok ne potvrdi da je pregledao. Lokalno: ne ide u knjigu ni u
		// razmjenu.
		`CREATE TABLE IF NOT EXISTS popravljena_vremena (
			tablica TEXT NOT NULL,
			zapis TEXT NOT NULL,
			letva TEXT NOT NULL,
			vrijednost TEXT NOT NULL,
			tko TEXT NOT NULL,
			vrijeme TEXT NOT NULL,
			kad DATETIME NOT NULL,
			pregledano DATETIME,
			PRIMARY KEY (tablica, zapis)
		) WITHOUT ROWID;`,
		// Dužnosti kojima je popravak upisao istek jer se onaj iz verzije
		// (verzija) nije dao pročitati: ostaju istekle dok ne stigne novija
		// verzija ili potpisana odluka (repository/apply_necitljivo_vrijeme.go).
		// Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS istek_popravkom (
			duznost TEXT PRIMARY KEY,
			verzija TEXT NOT NULL
		) WITHOUT ROWID;`,
		// Prijave grešaka i prijedlozi s ikone kukca; stanje je nova verzija
		// istog zapisa. Korisnik nije strani ključ: prijava ostaje i kad račun
		// ode, a na drugo računalo smije stići prije računa.
		`CREATE TABLE IF NOT EXISTS prijave_gresaka (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			ime TEXT NOT NULL DEFAULT '',
			uloga TEXT NOT NULL DEFAULT '',
			vrsta TEXT NOT NULL,
			opis TEXT NOT NULL,
			stranica TEXT NOT NULL DEFAULT '',
			naziv_stranice TEXT NOT NULL DEFAULT '',
			izdanje TEXT NOT NULL DEFAULT '',
			cvor TEXT NOT NULL DEFAULT '',
			sustav TEXT NOT NULL DEFAULT '',
			preglednik TEXT NOT NULL DEFAULT '',
			zaslon TEXT NOT NULL DEFAULT '',
			greske TEXT NOT NULL DEFAULT '[]',
			stanje TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			slika_otisak TEXT NOT NULL DEFAULT '',
			slika_bajtova INTEGER NOT NULL DEFAULT 0,
			slika_vrsta TEXT NOT NULL DEFAULT '',
			slika_istekla INTEGER NOT NULL DEFAULT 0,
			u_pomoci INTEGER NOT NULL DEFAULT 0,
			pitanje_za_objavu TEXT NOT NULL DEFAULT '',
			odgovor_za_objavu TEXT NOT NULL DEFAULT '',
			tema_objave TEXT NOT NULL DEFAULT '',
			objavio TEXT NOT NULL DEFAULT '',
			objavljeno_at DATETIME
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_gresaka_korisnik ON prijave_gresaka(user_id, id);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_gresaka_stanje ON prijave_gresaka(stanje, id);`,
		// Svaki odgovor je zaseban zapis. Prijava nije strani ključ: odgovor na
		// drugo računalo smije stići prije prijave.
		`CREATE TABLE IF NOT EXISTS prijave_gresaka_odgovori (
			id TEXT PRIMARY KEY,
			prijava_id TEXT NOT NULL,
			tekst TEXT NOT NULL,
			odgovorio TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_gresaka_odgovori ON prijave_gresaka_odgovori(prijava_id, id);`,
		// E-pošta administratorima o prijavi koja je nastala na ovom računalu.
		// Tablica je samo ovdje i ne putuje: po njoj se broje poruke u satu.
		`CREATE TABLE IF NOT EXISTS prijave_gresaka_posta (
			prijava_id TEXT PRIMARY KEY,
			poslano_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_gresaka_posta_vrijeme ON prijave_gresaka_posta(poslano_at);`,
		// Izvornik akta: sken akta s vlastoručnim potpisom i žigom; čuva se
		// bajt za bajt i više se ne generira
		`CREATE TABLE IF NOT EXISTS akti_izvornici (
			akt_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);`,
		// Slanje ovjerenih akata primateljima "na znanje": jedan redak po
		// adresi i pokušaju; ide u knjigu verzija pa ga vide svi čvorovi
		`CREATE TABLE IF NOT EXISTS akti_slanja (
			id TEXT PRIMARY KEY,
			akt_id TEXT NOT NULL,
			adresa TEXT NOT NULL,
			naziv TEXT NOT NULL DEFAULT '',
			skupina TEXT NOT NULL DEFAULT '',
			poslao_id TEXT NOT NULL DEFAULT '',
			poslao TEXT NOT NULL DEFAULT '',
			posiljatelj TEXT NOT NULL DEFAULT '',
			kad DATETIME NOT NULL,
			uspjelo INTEGER NOT NULL DEFAULT 0,
			greska TEXT NOT NULL DEFAULT '',
			cvor TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_akti_slanja_akt ON akti_slanja(akt_id);`,
		// Račun e-pošte korisnika za slanje akata: samo na ovom čvoru, lozinka
		// šifrirana ključem izvedenim iz ključa čvora; ne ide u knjigu verzija.
		// Uz nju stoji otisak lozinke računa u goCOP-u (HMAC ključem čvora):
		// kad se lozinka računa promijeni, i poništenjem na drugom čvoru,
		// spremljena lozinka e-pošte više ne vrijedi
		`CREATE TABLE IF NOT EXISTS posta_racuni (
			user_id TEXT PRIMARY KEY,
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			otisak_lozinke BLOB,
			updated_at DATETIME NOT NULL
		);`,
		// Račun za telemetriju na Geolux HydroViewu (hdv.voda.hr). Ključ je
		// šifra letve, a prazna šifra je račun čvora, koji vrijedi za svaku
		// letvu bez vlastitoga — tako svaki sektor može dodati svoj račun za
		// svoje postaje. Lozinka je šifrirana ključem izvedenim iz ključa
		// čvora i ostaje samo ovdje; ne ide ni u knjigu verzija ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS hidroview_racuni (
			letva TEXT PRIMARY KEY,
			adresa TEXT NOT NULL DEFAULT '',
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Računi čvora za zatvorene sustave koji nisu po letvi, npr.
		// mletva.voda.hr. Ključ je naziv sustava. Lozinka je šifrirana ključem
		// izvedenim iz ključa čvora, kao i za HydroView, i ne putuje razmjenom.
		`CREATE TABLE IF NOT EXISTS racuni_sustava (
			sustav TEXT PRIMARY KEY,
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Drugi korak prijave izvana (PIN na službenu e-poštu, zapamćena
		// računala, rezervni i privremeni kodovi): samo na ovom čvoru, ne
		// ide u knjigu. Tokeni i kodovi stoje samo kao HMAC ključem
		// izvedenim iz ključa čvora, pa ukradena baza ne otkriva ništa
		// upotrebljivo, a ni na drugom čvoru ne vrijede.
		//
		// Prijava na čekanju: lozinka je točna, a PIN ili kod još nije
		// upisan. id je HMAC tokena iz kolačića; pin_hash NULL znači da PIN
		// nije poslan i vrijede samo rezervni i privremeni kodovi.
		`CREATE TABLE IF NOT EXISTS prijave_na_cekanju (
			id BLOB PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			pin_hash BLOB,
			pokusaja INTEGER NOT NULL DEFAULT 0,
			poslano_na TEXT NOT NULL DEFAULT '',
			ip_address TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			posljednje_slanje DATETIME,
			expires_at DATETIME NOT NULL,
			created_at DATETIME NOT NULL,
			razlog TEXT NOT NULL DEFAULT '',
			lozinka_otisak BLOB
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_na_cekanju_user ON prijave_na_cekanju(user_id);`,
		// Zapamćeno računalo preskače PIN (nikad lozinku). Jedan token po
		// pregledniku, redak po (token, osoba), pa zajedničko računalo u
		// uredu radi za više ljudi; lozinka_otisak veže ga uz sažetak
		// lozinke, pa ga promjena lozinke na bilo kojem čvoru poništi.
		`CREATE TABLE IF NOT EXISTS zapamcena_racunala (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash BLOB NOT NULL,
			lozinka_otisak BLOB NOT NULL,
			user_agent TEXT NOT NULL DEFAULT '',
			ip_prvi TEXT NOT NULL DEFAULT '',
			ip_zadnji TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			last_used_at DATETIME,
			expires_at DATETIME NOT NULL,
			UNIQUE(token_hash, user_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_zapamcena_racunala_user ON zapamcena_racunala(user_id);`,
		// Rezervni kodovi osobe i privremeni kod od administratora; oznaka
		// (npr. R3, P) se vidi u kodu, pa se provjerava samo jedan sažetak
		`CREATE TABLE IF NOT EXISTS kodovi_prijave (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			vrsta TEXT NOT NULL,
			oznaka TEXT NOT NULL,
			kod_hash BLOB NOT NULL,
			izdao TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			expires_at DATETIME,
			used_at DATETIME
		);`,
		`CREATE INDEX IF NOT EXISTS idx_kodovi_prijave_user ON kodovi_prijave(user_id, oznaka);`,
		// Opće postavke organizacije koje se uređuju u programu i dijele među
		// čvorovima (npr. poslužitelj e-pošte); vrijednost je JSON ili tekst
		`CREATE TABLE IF NOT EXISTS postavke (
			id TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Potpis e-pošte korisnika (HTML iz uređivača); ide knjigom verzija
		`CREATE TABLE IF NOT EXISTS posta_potpisi (
			user_id TEXT PRIMARY KEY,
			html TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Skenirani žig centra po sektoru, za PDF ovjerenog akta
		`CREATE TABLE IF NOT EXISTS zigovi (
			sektor TEXT PRIMARY KEY,
			mime TEXT NOT NULL,
			slika BLOB NOT NULL,
			uredio TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		// Skenirani vlastoručni potpis korisnika, šifriran ključem čvora; samo
		// lokalno, ne ide u knjigu verzija
		`CREATE TABLE IF NOT EXISTS potpisi_slike (
			user_id TEXT PRIMARY KEY,
			mime TEXT NOT NULL,
			slika BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Elektronički potpis: osobni ključevi (privatni dio šifriran lozinkom
		// osobe) i izdavatelji čvorova; oboje putuje knjigom verzija
		`CREATE TABLE IF NOT EXISTS potpisni_kljucevi (
			user_id TEXT PRIMARY KEY,
			ime TEXT NOT NULL DEFAULT '',
			cert BLOB NOT NULL,
			kljuc BLOB NOT NULL,
			sol BLOB NOT NULL,
			izdao TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS potpisni_izdavatelji (
			cvor TEXT PRIMARY KEY,
			cert BLOB NOT NULL,
			created_at DATETIME NOT NULL
		);`,
		// Potpisani PDF dnevnog lista: vodočuvar pri predaji, rukovoditelj pri ovjeri
		`CREATE TABLE IF NOT EXISTS vodocuvarski_izvornici (
			list_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		// Prijave i obavijesti s terena: dokument vodočuvara s fotografijama;
		// prijava i potpisani PDF putuju knjigom, izvorne slike su lokalne i
		// brišu se nakon roka
		`CREATE TABLE IF NOT EXISTS prijave (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			ime TEXT NOT NULL DEFAULT '',
			sektor TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			broj INTEGER NOT NULL DEFAULT 0,
			godina INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT '',
			naslov TEXT NOT NULL DEFAULT '',
			opis TEXT NOT NULL DEFAULT '',
			datum TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'NACRT',
			podaci TEXT NOT NULL DEFAULT '{}',
			objavljeno_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prijave_sektor ON prijave(sektor, area_id, datum);`,
		// izvornici prijava: bajtovi PDF-a su u spremištu sadržaja (sadrzaj.db),
		// ovdje samo otisak po kojem se čitaju
		`CREATE TABLE IF NOT EXISTS prijave_izvornici (
			prijava_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		// Vodočuvarski dnevnik: dnevni listovi po vodočuvaru, kao papirna knjiga
		`CREATE TABLE IF NOT EXISTS vodocuvarski_listovi (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			ime TEXT NOT NULL DEFAULT '',
			sektor TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			datum DATE NOT NULL,
			broj INTEGER NOT NULL DEFAULT 0,
			od TEXT NOT NULL DEFAULT '',
			do_ TEXT NOT NULL DEFAULT '',
			prilike TEXT NOT NULL DEFAULT '',
			naredbe TEXT NOT NULL DEFAULT '',
			opis TEXT NOT NULL DEFAULT '',
			zapazanja TEXT NOT NULL DEFAULT '',
			ocitanja TEXT NOT NULL DEFAULT '',
			zadaci TEXT NOT NULL DEFAULT '[]',
			upisi TEXT NOT NULL DEFAULT '[]',
			prijave TEXT NOT NULL DEFAULT '[]',
			parafe TEXT NOT NULL DEFAULT '[]',
			predano_at DATETIME,
			potvrdio_id TEXT NOT NULL DEFAULT '',
			potvrdio TEXT NOT NULL DEFAULT '',
			potvrdeno_at DATETIME,
			cvor TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_vodocuvarski_user ON vodocuvarski_listovi(user_id, datum);`,
		`CREATE INDEX IF NOT EXISTS idx_vodocuvarski_area ON vodocuvarski_listovi(sektor, area_id, datum);`,
		// Zadaci rukovoditelja vodočuvaru; otvoreni stoje na svakom novom listu
		`CREATE TABLE IF NOT EXISTS vodocuvarski_zadaci (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			sektor TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			tekst TEXT NOT NULL,
			zadao_id TEXT NOT NULL DEFAULT '',
			zadao TEXT NOT NULL DEFAULT '',
			zadano_at DATETIME NOT NULL,
			za TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'OTVOREN',
			obavljeno TEXT NOT NULL DEFAULT '',
			obavljeno_at DATETIME,
			list_id TEXT NOT NULL DEFAULT '',
			cvor TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_vodocuvarski_zadaci ON vodocuvarski_zadaci(user_id, status, zadano_at);`,
		// Špranca akata po sektoru: pravna osnova, članci, završna rečenica
		`CREATE TABLE IF NOT EXISTS akti_sprance (
			sektor TEXT PRIMARY KEY,
			podaci TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Registar stalnih primatelja akata po sektoru i branjenom području
		`CREATE TABLE IF NOT EXISTS primatelji (
			id TEXT PRIMARY KEY,
			sektor TEXT NOT NULL,
			area_id INTEGER NOT NULL DEFAULT 0,
			naziv TEXT NOT NULL,
			email TEXT NOT NULL DEFAULT '',
			skupina TEXT NOT NULL DEFAULT '',
			od_stupnja TEXT NOT NULL DEFAULT '',
			redoslijed INTEGER NOT NULL DEFAULT 0,
			aktivan INTEGER NOT NULL DEFAULT 1,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_mts_potrebe_skladiste ON mts_potrebe(skladiste_id, godina);`,

		`CREATE TABLE IF NOT EXISTS obracun_postavke (
			id TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS koeficijenti (
			id TEXT PRIMARY KEY,
			mjesto TEXT NOT NULL,
			razred TEXT NOT NULL,
			k REAL NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			full_name TEXT NOT NULL,
			title TEXT,
			is_global_admin INTEGER NOT NULL DEFAULT 0,
			must_change_password INTEGER NOT NULL DEFAULT 1,
			org_type TEXT NOT NULL,
			org_name TEXT,
			phone TEXT,
			mobile_phone TEXT,
			short_phone TEXT,
			short_mobile TEXT,
			email TEXT,
			is_active INTEGER NOT NULL DEFAULT 1,
			last_login_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			pin_adresa_potvrdena TEXT NOT NULL DEFAULT '',
			pin_adresa_potvrdio TEXT NOT NULL DEFAULT '',
			pin_adresa_potvrdena_kad DATETIME,
			odlazak TEXT NOT NULL DEFAULT '',
			odlazak_dan DATETIME
		);`,
		// Računi iz prvog punjenja čiji popis privremenih lozinki još nije
		// preuzet, sa sažetkom koji su tada dobili i vremenom prvog punjenja
		// (pocetne_lozinke.go). Samo na ovom čvoru: ne ide razmjenom.
		`CREATE TABLE IF NOT EXISTS pocetne_lozinke_cekaju (
			user_id TEXT PRIMARY KEY,
			password_hash TEXT NOT NULL,
			napunjeno DATETIME
		);`,
		// Retci koje je prvo punjenje upisalo na ovom računalu, a koji još
		// nemaju verziju u knjizi: djelatnici, njihove dužnosti, sektori i
		// branjena područja (punjenje_za_knjigu.go). Upisuje ih
		// repository.UpisiPunjenje i briše oznaku; primanje u postojeću
		// mrežu oznake odbaci (OdbaciPunjenje). Samo na ovom čvoru: ne ide
		// razmjenom.
		`CREATE TABLE IF NOT EXISTS punjenje_za_knjigu (
			entity TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			PRIMARY KEY (entity, entity_id)
		);`,

		`CREATE TABLE IF NOT EXISTS duties (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			role TEXT NOT NULL,
			scope_type TEXT NOT NULL,
			sector_id TEXT REFERENCES sectors(id),
			area_id INTEGER REFERENCES areas(id),
			section_codes TEXT,
			is_primary INTEGER NOT NULL DEFAULT 1,
			is_temporary INTEGER NOT NULL DEFAULT 0,
			reason TEXT,
			assigned_by TEXT REFERENCES users(id),
			created_at DATETIME NOT NULL,
			expires_at DATETIME,
			is_active INTEGER NOT NULL DEFAULT 1
		);`,

		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			viewing_as TEXT REFERENCES users(id) ON DELETE SET NULL,
			ip_address TEXT,
			user_agent TEXT,
			expires_at DATETIME NOT NULL,
			created_at DATETIME NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS sync_log (
			id TEXT PRIMARY KEY,
			node_id TEXT NOT NULL,
			table_name TEXT NOT NULL,
			record_id TEXT NOT NULL,
			action TEXT NOT NULL,
			data_json TEXT NOT NULL,
			created_at DATETIME NOT NULL
		);`,

		// description je izvorni opis dionice (voda, obala, obuhvat, stacionaža);
		// strukturirani dio živi u watercourse_code, bank, rkm_from, rkm_to.
		`CREATE TABLE IF NOT EXISTS sections (
			code TEXT PRIMARY KEY,
			area_id INTEGER NOT NULL REFERENCES areas(id),
			sector_id TEXT NOT NULL REFERENCES sectors(id),
			description TEXT NOT NULL,
			description_custom INTEGER NOT NULL DEFAULT 0,
			length_km REAL,
			embankment_km REAL,
			watercourse_code TEXT NOT NULL DEFAULT '',
			bank TEXT NOT NULL DEFAULT '',
			rkm_from REAL,
			rkm_to REAL,
			protected_area TEXT,
			embankments TEXT,
			structures TEXT,
			gauges TEXT,
			notes TEXT,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS counties (
			id INTEGER PRIMARY KEY,
			code TEXT UNIQUE,
			name TEXT NOT NULL,
			seat TEXT NOT NULL,
			prefect TEXT,
			area_sqkm INTEGER,
			population INTEGER,
			email TEXT,
			phone TEXT,
			website TEXT NOT NULL DEFAULT ''
		);`,

		`CREATE TABLE IF NOT EXISTS municipalities (
			id INTEGER PRIMARY KEY,
			county_id INTEGER NOT NULL REFERENCES counties(id),
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			head_title TEXT,
			head_name TEXT,
			postal_code TEXT,
			area_sqkm REAL,
			population INTEGER,
			email TEXT NOT NULL DEFAULT '',
			phone TEXT NOT NULL DEFAULT '',
			website TEXT NOT NULL DEFAULT ''
		);`,

		`CREATE TABLE IF NOT EXISTS settlements (
			id INTEGER PRIMARY KEY,
			municipality_id INTEGER NOT NULL REFERENCES municipalities(id),
			county_id INTEGER NOT NULL REFERENCES counties(id),
			name TEXT NOT NULL,
			postal_code TEXT,
			population INTEGER
		);`,

		`CREATE TABLE IF NOT EXISTS section_territories (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			county_id INTEGER NOT NULL REFERENCES counties(id),
			municipality_id INTEGER NOT NULL REFERENCES municipalities(id),
			settlement_id INTEGER REFERENCES settlements(id),
			created_at DATETIME NOT NULL
		);`,

		// Vodomjerne postaje — globalni registar. Ista postaja mjerodavna je za
		// više dionica, pa veza ide preko section_stations.
		// Pragovi su u centimetrima na vodomjeru i popunjeni su samo kad su takvi
		// i u dokumentaciji; zadani kao apsolutna kota ili kao uputa iz pravilnika
		// ostaju u pripadajućem *_raw stupcu i ne ulaze u izračun faze obrane.
		`CREATE TABLE IF NOT EXISTS stations (
			id TEXT PRIMARY KEY,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			-- voda na kojoj vodomjer stoji; prazno kad dokumentacija ne tvrdi
			watercourse TEXT NOT NULL DEFAULT '',
			watercourse_source TEXT NOT NULL DEFAULT '',
			water_area TEXT NOT NULL DEFAULT '',
			stationing TEXT NOT NULL DEFAULT '',

			-- Kota nule vodomjera u dva visinska sustava. zero_datum je preuzeta
			-- iz dokumentacije dionica i vodi se u starom sustavu; zero_datum_new
			-- upisuje se ručno i ne izvodi se preračunom iz stare.
			zero_datum REAL,
			zero_datum_system TEXT NOT NULL DEFAULT 'TRST',
			zero_datum_new REAL,
			zero_datum_new_system TEXT NOT NULL DEFAULT 'HVRS71',
			zero_datum_baltic REAL,
			zero_datum_baltic_system TEXT NOT NULL DEFAULT '',
			zero_datum_baltic_source TEXT NOT NULL DEFAULT '',
			zero_datum_history TEXT NOT NULL DEFAULT '[]',
			extremes TEXT NOT NULL DEFAULT '[]',
			return_levels TEXT NOT NULL DEFAULT '[]',
			javni_url TEXT NOT NULL DEFAULT '',
			javni_uvoz INTEGER NOT NULL DEFAULT 0,
			telemetrija_site TEXT NOT NULL DEFAULT '',
			telemetrija_uvoz INTEGER NOT NULL DEFAULT 0,
			kota_nm INTEGER NOT NULL DEFAULT 0,
			prate_sektori TEXT NOT NULL DEFAULT '',
			prate_podrucja TEXT NOT NULL DEFAULT '',
			umjerenje_odsjecak REAL,
			umjerenje_nagib REAL,
			povijest TEXT NOT NULL DEFAULT '',
			opis_vodokaza TEXT NOT NULL DEFAULT '',
			datum_osnivanja TEXT NOT NULL DEFAULT '',
			zero_datum_source TEXT NOT NULL DEFAULT '',
			zero_datum_method TEXT NOT NULL DEFAULT '',
			zero_datum_survey_date TEXT NOT NULL DEFAULT '',
			zero_datum_document_date TEXT NOT NULL DEFAULT '',

			prep_cm INTEGER,
			prep_raw TEXT NOT NULL DEFAULT '',
			regular_cm INTEGER,
			regular_raw TEXT NOT NULL DEFAULT '',
			emergency_cm INTEGER,
			emergency_raw TEXT NOT NULL DEFAULT '',
			state_cm INTEGER,
			state_raw TEXT NOT NULL DEFAULT '',
			record_cm INTEGER,
			record_raw TEXT NOT NULL DEFAULT '',

			notes TEXT NOT NULL DEFAULT '',
			source_name TEXT NOT NULL DEFAULT '',
			needs_review INTEGER NOT NULL DEFAULT 0,
			review_note TEXT NOT NULL DEFAULT '',
			latitude REAL,
			longitude REAL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		// Registar vodnih tijela. Kostur je Odluka o popisu voda I. reda
		// (NN 79/2010), dopunjen vodama koje na tom popisu nisu.
		`CREATE TABLE IF NOT EXISTS watercourses (
			code TEXT PRIMARY KEY,
			official_name TEXT NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			subcategory TEXT NOT NULL DEFAULT '',
			wiki_slug TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT '',
			length_km REAL,
			basin_km2 REAL,
			avg_flow_m3s REAL,
			source TEXT NOT NULL DEFAULT '',
			mouth TEXT NOT NULL DEFAULT '',
			flows_into TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			geometry TEXT NOT NULL DEFAULT ''
		);`,

		// Kvazi-kišomjeri: točke na kojima se za prognozu čitaju oborina i
		// snijeg, po slivovima između letvi i po visinskim pojasima
		`CREATE TABLE IF NOT EXISTS kisomjeri (
			code TEXT PRIMARY KEY,
			naziv TEXT NOT NULL,
			sliv TEXT NOT NULL DEFAULT '',
			pojas TEXT NOT NULL DEFAULT '',
			latitude REAL NOT NULL,
			longitude REAL NOT NULL,
			visina REAL,
			srednja_visina REAL,
			km2 REAL,
			tezina REAL,
			aktivan INTEGER NOT NULL DEFAULT 1,
			napomena TEXT NOT NULL DEFAULT '',
			vrsta TEXT NOT NULL DEFAULT 'izvedeni',
			izvor TEXT NOT NULL DEFAULT '',
			izvor_sifra TEXT NOT NULL DEFAULT '',
			korak TEXT NOT NULL DEFAULT '',
			letva TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		// Slivovi: dio sliva između susjednih letvi, s poligonom za kartu
		`CREATE TABLE IF NOT EXISTS slivovi (
			oznaka TEXT PRIMARY KEY,
			naziv TEXT NOT NULL,
			km2 REAL,
			geometry TEXT NOT NULL DEFAULT '',
			napomena TEXT NOT NULL DEFAULT ''
		);`,

		// Mjerodavni vodomjeri pojedine dionice
		`CREATE TABLE IF NOT EXISTS section_stations (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			station_id TEXT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL,
			UNIQUE(section_code, station_id)
		);`,

		// Nazivi razina ustroja (sektor, branjeno područje…) kako ih zove
		// organizacija koja program koristi; jedan zapis, putuje razmjenom
		`CREATE TABLE IF NOT EXISTS org_terms (
			id TEXT PRIMARY KEY,
			sector TEXT NOT NULL DEFAULT '',
			sectors TEXT NOT NULL DEFAULT '',
			area TEXT NOT NULL DEFAULT '',
			areas TEXT NOT NULL DEFAULT '',
			area_short TEXT NOT NULL DEFAULT '',
			sector_office TEXT NOT NULL DEFAULT '',
			area_office TEXT NOT NULL DEFAULT '',
			center TEXT NOT NULL DEFAULT '',
			subcenter TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL,
			org_name TEXT NOT NULL DEFAULT '',
			level1_unit TEXT NOT NULL DEFAULT '',
			level1_center TEXT NOT NULL DEFAULT '',
			level1_center_short TEXT NOT NULL DEFAULT '',
			sector_office_short TEXT NOT NULL DEFAULT '',
			center_short TEXT NOT NULL DEFAULT '',
			area_office_short TEXT NOT NULL DEFAULT '',
			logo_mime TEXT NOT NULL DEFAULT '',
			logo BLOB,
			login_info TEXT NOT NULL DEFAULT '',
			role_labels TEXT NOT NULL DEFAULT '',
			org_legal_form TEXT NOT NULL DEFAULT '',
			org_registry_no TEXT NOT NULL DEFAULT '',
			org_tax_id TEXT NOT NULL DEFAULT '',
			pomoc TEXT NOT NULL DEFAULT ''
		);`,

		// Pretplate: koje kanale (vrsta/područje/godina) ovo računalo prati.
		// Lokalno, ne putuje (vidi pretplate.Subscription).
		`CREATE TABLE IF NOT EXISTS subscriptions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL DEFAULT '',
			sector_id TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			year_from INTEGER NOT NULL DEFAULT 0,
			year_to INTEGER NOT NULL DEFAULT 0,
			razina TEXT NOT NULL DEFAULT 'sve',
			drzi_dana INTEGER NOT NULL DEFAULT 0
		);`,

		// Uloge ovog računala za cijelu mrežu: preuzima li vodostaje s
		// izvora i izdaje li prognozu. Lokalno, ne putuje (vidi ulogecvora.Uloge).
		`CREATE TABLE IF NOT EXISTS uloge_cvora (
			kljuc TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL
		);`,

		// Stanje razmjene s pojedinim čvorom: odnos ovog čvora s tim, ostaje
		// lokalno i ne putuje (vidi peers.SyncState)
		`CREATE TABLE IF NOT EXISTS peer_sync (
			node_id TEXT PRIMARY KEY,
			their_frontier TEXT NOT NULL DEFAULT '{}',
			last_attempt DATETIME,
			last_ok DATETIME,
			last_error TEXT NOT NULL DEFAULT '',
			applied INTEGER NOT NULL DEFAULT 0,
			sent INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			fails INTEGER NOT NULL DEFAULT 0
		);`,

		// Rupe u nizu knjige (G4b, peers/rupe.go): po autoru i kanalu dva
		// raspona version_id (od, do]. U odbijeno ovo računalo verzije samo
		// odbija, pa ih ne traži; u trazi ih možda nema, a treba ih, pa ih
		// traži od drugih. Ni za jedno ne jamči drugima. Prazan raspon je
		// '' i '', a retka bez ijedne rupe nema. trazi_nastalo je kad je
		// trazi postao neprazan (pločica). Lokalno: ne ide u knjigu, zapis
		// čvora ni peer_sync, pa 0.0.38 tablicu ne čita.
		`CREATE TABLE IF NOT EXISTS rupe_knjige (
			node_id TEXT NOT NULL,
			channel TEXT NOT NULL,
			odbijeno_od TEXT NOT NULL DEFAULT '',
			odbijeno_do TEXT NOT NULL DEFAULT '',
			trazi_od TEXT NOT NULL DEFAULT '',
			trazi_do TEXT NOT NULL DEFAULT '',
			trazi_nastalo DATETIME,
			PRIMARY KEY (node_id, channel)
		);`,

		// Pravilo čuvanja pod kojim su zapisani odbijeni rasponi u
		// rupe_knjige: mjeseci, poredane praćene letve (JSON) i najveći rub
		// ograde (RFC3339 UTC). Po njemu se vidi da je pravilo prošireno, pa
		// se odbijeno traži. Bez retka jednokratni korak pri prvom pokretanju
		// (peers.prviKorak) još nije napravljen. Lokalno, kao i rupe_knjige.
		`CREATE TABLE IF NOT EXISTS rupe_pravilo (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			mjeseci INTEGER NOT NULL,
			pracene TEXT NOT NULL DEFAULT '[]',
			rub TEXT NOT NULL DEFAULT '',
			zapisano DATETIME NOT NULL
		);`,

		// Zapis odbijenih i djelomično razumljenih poruka razmjene (G7,
		// peers/odbijeno.go): koliko je čega bilo po danu (UTC), vrsti,
		// putu, razlogu i računalu, bez sadržaja zapisa i bez adresa. Čuva
		// se 30 dana. Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS razmjena_odbijeno (
			dan TEXT NOT NULL,
			vrsta TEXT NOT NULL,
			put TEXT NOT NULL DEFAULT '',
			razlog TEXT NOT NULL,
			racunalo TEXT NOT NULL DEFAULT '',
			broj INTEGER NOT NULL,
			zadnje DATETIME NOT NULL,
			PRIMARY KEY (dan, vrsta, put, razlog, racunalo)
		);`,

		// Zapis poziva alata pomoćnika (pomocnik/zapis.go): tko, koji
		// alat, skraćen ulaz, koliko je trajalo, ishod i odakle je poziv
		// došao. Odgovor alata se ne pamti. Lokalno: ne ide u knjigu ni u
		// razmjenu; svaki čvor pamti pozive na sebi.
		`CREATE TABLE IF NOT EXISTS pomocnik_pozivi (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			vrijeme DATETIME NOT NULL,
			korisnik_id TEXT NOT NULL DEFAULT '',
			alat TEXT NOT NULL,
			ulaz TEXT NOT NULL DEFAULT '',
			trajanje_ms INTEGER NOT NULL DEFAULT 0,
			ishod TEXT NOT NULL,
			greska TEXT NOT NULL DEFAULT '',
			izvor TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_pomocnik_pozivi_korisnik ON pomocnik_pozivi(korisnik_id, vrijeme);`,

		// Osobni ključevi pomoćnika (pomocnik/kljucevi.go): ključ kojim
		// program s modelom ulazi na /mcp u ime korisnika. Pamti se samo
		// sažetak (SHA-256) ključa, nikad sam ključ. Lokalno, kao lozinke
		// sesija: ne ide u knjigu ni u razmjenu, ključ vrijedi samo na
		// čvoru na kojem je izrađen.
		`CREATE TABLE IF NOT EXISTS pomocnik_kljucevi (
			id TEXT PRIMARY KEY,
			korisnik_id TEXT NOT NULL,
			ime TEXT NOT NULL,
			sazetak TEXT NOT NULL UNIQUE,
			izraden DATETIME NOT NULL,
			zadnja_upotreba DATETIME,
			opozvan DATETIME
		);`,
		`CREATE INDEX IF NOT EXISTS idx_pomocnik_kljucevi_korisnik ON pomocnik_kljucevi(korisnik_id, izraden);`,

		// Primljene promjene prava koje čekaju potvrdu globalnog
		// administratora (repository/apply_ograda_prava.go): po jedna za
		// svaku verziju računa ili dužnosti koja nekome daje ili oduzima
		// upravu organizacije ili mijenja račun globalnog administratora.
		// Verzija je u knjizi; ovdje je samo odluka ovog računala o
		// površini. preneseno = 1: odluka je prenesena s ranije verzije
		// istog zapisa. Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS prava_na_potvrdi (
			version_id TEXT PRIMARY KEY,
			entity TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			racun TEXT NOT NULL DEFAULT '',
			promjene TEXT NOT NULL,
			otisak TEXT NOT NULL,
			preneseno INTEGER NOT NULL DEFAULT 0,
			stanje TEXT NOT NULL,
			stiglo DATETIME NOT NULL,
			odlucio TEXT NOT NULL DEFAULT '',
			odluceno DATETIME
		);`,
		`CREATE INDEX IF NOT EXISTS idx_prava_na_potvrdi_zapis ON prava_na_potvrdi(entity, entity_id, version_id);`,
		// Verzije računa i dužnosti napisane na ovom računalu
		// (repository/apply_potvrda_stanje.go): na ovom računalu vrijede i
		// dok ih računalo s ključem mreže ne potvrdi. Verzija s imenom ovog
		// računala koja je stigla razmjenom ovdje nije, pa ne vrijedi kao
		// vlastita. kljucem = 1: računalo je tada držalo ključ mreže i
		// potpisalo što treba, pa verzija vrijedi samo koliko i drugdje.
		// kljucem = 2: verzija se više ne vodi kao vlastita, jer bi s
		// potpisom svih takvih mreža ostala bez globalnog administratora
		// (repository/apply_preuzet_kljuc.go).
		// Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS prava_vlastite (
			version_id TEXT PRIMARY KEY,
			kljucem INTEGER NOT NULL DEFAULT 0
		);`,
		// Primljene verzije računa koje računalo s ključem mreže još nije
		// usporedilo s odlukama (repository/apply_za_pregled.go). Dok je verzija
		// ovdje, njezin račun (racun) ne mijenja se na površini. Lokalno: ne
		// ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS racuni_za_pregled (
			version_id TEXT PRIMARY KEY,
			racun TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_racuni_za_pregled_racun ON racuni_za_pregled(racun);`,
		// Jedan redak dok računalo radi bez ključa mreže, pa primljene izmjene
		// računa ne uspoređuje s odlukama. Kad ključ dobije, po njemu zna da to
		// mora nadoknaditi (repository/apply_za_pregled.go). Lokalno: ne ide u
		// knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS racuni_bez_usporedbe (id INTEGER PRIMARY KEY CHECK (id = 1));`,
		// Računi kojima je prvo pokretanje novog programa vratilo izmjenu koju
		// je prije pregazila prijava s drugog računala
		// (repository/vracene_izmjene.go), za Održavanje baze: ime i što se
		// vratilo, bez lozinke i sažetka. Lokalno: ne ide u knjigu ni u
		// razmjenu.
		`CREATE TABLE IF NOT EXISTS vracene_izmjene_racuna (
			racun TEXT PRIMARY KEY,
			ime TEXT NOT NULL,
			vraceno TEXT NOT NULL,
			pregledati INTEGER NOT NULL DEFAULT 0,
			kad DATETIME NOT NULL
		);`,

		// Dužnosti koje je prvo pokretanje novog programa ugasilo, jer su već
		// bile opozvane, a izmjena s drugog računala ih je vratila
		// (repository/opozvane_duznosti.go), za Održavanje baze. Lokalno: ne ide
		// u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS opozvane_duznosti (
			id TEXT PRIMARY KEY,
			ime TEXT NOT NULL,
			duznost TEXT NOT NULL,
			opozvano DATETIME NOT NULL,
			glavna TEXT NOT NULL DEFAULT '',
			kad DATETIME NOT NULL
		);`,

		// Zapamćen ishod provjere stare zajedničke početne lozinke
		// (web/stare_lozinke.go): otvara li ona račun s tim sažetkom lozinke.
		// Ključ je otisak sažetka (SHA-256), ne sam sažetak, uz oznaku
		// inačice stare lozinke. Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS stara_lozinka_ishod (
			otisak TEXT PRIMARY KEY,
			inacica TEXT NOT NULL,
			otvara INTEGER NOT NULL
		);`,

		// Zadnji zahtjev za obnovu članstva koji je ovo računalo obradilo, po
		// računalu (G9a, peers/obnova.go): isti zahtjev se ne obrađuje
		// dvaput. Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS obnova_obradjena (
			node_id TEXT PRIMARY KEY,
			potpis TEXT NOT NULL,
			kad DATETIME NOT NULL
		);`,

		// Članstva i ovlasti za primanje koje je ovo računalo obnovilo
		// ključem mreže, i što je obnovljeno (JSON potvrde). Kad stigne
		// opoziv obnovljenoga, opoziva se i obnova (peers/obnova_opozvanog.go).
		// Lokalno: ne ide u knjigu ni u razmjenu.
		`CREATE TABLE IF NOT EXISTS obnove_kljucem (
			potpis TEXT PRIMARY KEY,
			vrsta TEXT NOT NULL,
			obnova TEXT NOT NULL,
			osnova TEXT NOT NULL
		);`,

		// Što je administrator na ovom računalu s ključem mreže svjesno
		// potvrdio (peers/obnova_opozvanog.go): potpisi članstava i ovlasti
		// koje je ovdje izdao, i oznake opoziva unatoč kojima je računalo
		// gumbom Obnovi ostavio u mreži. Na njih ploča više ne upozorava.
		// Lokalno.
		`CREATE TABLE IF NOT EXISTS svjesne_potvrde (
			oznaka TEXT PRIMARY KEY
		);`,

		// Poznati čvorovi. Identitet čvora je njegov javni ključ; adresa je
		// promjenjiva. Popis se sinkronizira kao i sve drugo.
		`CREATE TABLE IF NOT EXISTS peers (
			node_id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			public_key TEXT NOT NULL,
			addresses TEXT NOT NULL DEFAULT '[]',
			is_bootstrap INTEGER NOT NULL DEFAULT 0,
			last_seen DATETIME,
			last_sync DATETIME,
			last_sync_note TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);`,

		// Mreža kojoj ovaj čvor pripada: naziv i javni ključ mreže. Privatni
		// ključ mreže NIJE u bazi — leži u datoteci network-key samo na
		// čvorovima čiji vlasnici smiju primati članove.
		`CREATE TABLE IF NOT EXISTS network (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			name TEXT NOT NULL,
			public_key TEXT NOT NULL,
			joined_at DATETIME NOT NULL
		);`,

		// Članstva: potpis mrežnog ključa nad javnim ključem čvora. Povjerenje
		// na vratima razmjene = važeće članstvo NAŠE mreže, ne "postoji u
		// popisu". Sinkroniziraju se; opoziv je arhiviranje.
		`CREATE TABLE IF NOT EXISTS memberships (
			node_id TEXT PRIMARY KEY,
			public_key TEXT NOT NULL,
			network TEXT NOT NULL,
			issued_by TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			expires_at DATETIME NOT NULL,
			signature TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			primatelj TEXT NOT NULL DEFAULT ''
		);`,

		// Ovlasti primatelja: ključ mreže dopušta članu da prima druge
		// (razmjena.Ovlast). Sinkroniziraju se; opoziv je arhiviranje uz
		// zapis u opozivima.
		`CREATE TABLE IF NOT EXISTS ovlasti (
			node_id TEXT PRIMARY KEY,
			public_key TEXT NOT NULL,
			network TEXT NOT NULL,
			issued_by TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			expires_at DATETIME NOT NULL,
			signature TEXT NOT NULL,
			created_at DATETIME NOT NULL
		);`,

		// Opozivi potvrda (članstvo ili ovlast), po ključu i trenutku
		// izdavanja: potvrda koju čvor pokaže pri spajanju ne vrijedi ako je
		// opozvana, iako potpis i rok i dalje štimaju. Opozvana ovlast
		// poništava i sva članstva koja je primatelj potpisao. Opoziv
		// potpisuje ključ mreže (ili primatelj, za članstvo koje je izdao);
		// nepotpisan se zanemaruje, a opoziv se ne poništava.
		`CREATE TABLE IF NOT EXISTS opozivi (
			id TEXT PRIMARY KEY,
			vrsta TEXT NOT NULL,
			node_id TEXT NOT NULL,
			public_key TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			opozvano_at DATETIME NOT NULL,
			opozvao TEXT NOT NULL DEFAULT '',
			potpisnik TEXT NOT NULL DEFAULT '',
			potpis TEXT NOT NULL DEFAULT ''
		);`,

		// Hidrotehnički objekti: crpne stanice, ustave, sifoni... Zaseban zapis s
		// vlastitim podacima, na koji se vežu očitanja i dnevnik rada.
		`CREATE TABLE IF NOT EXISTS structures (
			id TEXT PRIMARY KEY,
			code TEXT UNIQUE NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL,
			sector_id TEXT NOT NULL REFERENCES sectors(id),
			area_id INTEGER NOT NULL REFERENCES areas(id),
			watercourse_code TEXT NOT NULL DEFAULT '',
			station_id TEXT NOT NULL DEFAULT '',
			zero_datum REAL,
			zero_datum_system TEXT NOT NULL DEFAULT '',
			capacity_text TEXT NOT NULL DEFAULT '',
			start_cm INTEGER,
			start_text TEXT NOT NULL DEFAULT '',
			stop_cm INTEGER,
			stop_text TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT '',
			latitude REAL,
			longitude REAL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS section_structures (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			structure_id TEXT NOT NULL REFERENCES structures(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL,
			UNIQUE(section_code, structure_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_structures_area ON structures(area_id);`,
		`CREATE INDEX IF NOT EXISTS idx_section_structures_section ON section_structures(section_code);`,

		// Očitanja vodostaja: jedan tok za letve postaja i objekata.
		// Letva je ili postaja (station_id) ili objekt (structure_id).
		`CREATE TABLE IF NOT EXISTS readings (
			id TEXT PRIMARY KEY,
			station_id TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			measured_at DATETIME NOT NULL,
			level_cm INTEGER,
			level2_cm INTEGER,
			temp_c REAL,
			flow_m3s REAL,
			temp_note TEXT NOT NULL DEFAULT '',
			flow_method TEXT NOT NULL DEFAULT '',
			flow_note TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT 'RUČNO',
			origin TEXT NOT NULL DEFAULT '',
			quality TEXT NOT NULL DEFAULT '',
			derived_from TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL DEFAULT '',
			source_ref TEXT NOT NULL DEFAULT '',
			observer TEXT NOT NULL DEFAULT '',
			user_id TEXT NOT NULL DEFAULT '',
			structure_state TEXT NOT NULL DEFAULT '',
			gate TEXT NOT NULL DEFAULT '',
			ag_hours_1 INTEGER,
			ag_hours_2 INTEGER,
			ag_hours_3 INTEGER,
			note TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			channel TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_readings_station_time ON readings(station_id, measured_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_readings_structure_time ON readings(structure_id, measured_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_readings_source_ref ON readings(source_ref);`,

		// Vrijednosti očitanja odbačene jer su izvan raspona (Odluke (8. 10.
		// 2026.), pitanje 21). Nije očitanje, nego trag da mjerilo ili zapis
		// nije ispravan; stranica letve iz nje pokazuje koliko je odbačeno i
		// što zadnje. Sinkronizira se (entitet odbacena_ocitanja, u kanalu
		// očitanja letve), jer preuzima jedan čvor, a broj treba vidjeti
		// svaki koji letvu prati. Ista vrijednost istog trenutka s istog
		// izvora upisuje se jednom, pa satno preuzimanje istog prozora ni
		// drugi čvor koji preuzima istu letvu ne udvostručuju broj; id je
		// izveden iz tih podataka i isti je na svakom čvoru.
		`CREATE TABLE IF NOT EXISTS odbacena_ocitanja (
			id TEXT NOT NULL DEFAULT '',
			letva TEXT NOT NULL,
			kad DATETIME NOT NULL,
			polje TEXT NOT NULL,
			izvor TEXT NOT NULL DEFAULT '',
			opis TEXT NOT NULL DEFAULT '',
			zabiljezeno DATETIME NOT NULL,
			PRIMARY KEY (letva, kad, polje, izvor)
		);`,

		// Letve čiju povijest ovaj čvor drži u cijelosti. Tablica je LOKALNA:
		// ne sinkronizira se, jer je odluka o mjestu na disku stvar ovog
		// računala, a ne mreže.
		`CREATE TABLE IF NOT EXISTS defense_episodes (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			station_id TEXT NOT NULL DEFAULT '',
			started_at DATETIME NOT NULL,
			-- prazno dok obrana traje
			ended_at DATETIME,
			phase TEXT NOT NULL DEFAULT '',
			peak_cm INTEGER,
			peak_at DATETIME,
			-- proglašenje je odluka, ne izvod iz brojeva: tko je proglasio, po
			-- čemu, i kad je vodostaj prešao prag (zna biti i poslije odluke)
			declared_by TEXT NOT NULL DEFAULT '',
			basis TEXT NOT NULL DEFAULT '',
			threshold_at DATETIME,
			ended_by TEXT NOT NULL DEFAULT '',
			-- OČITANJA (utvrđena računom) ili OPERATER (upisana rukom);
			-- računom utvrđena epizoda smije se preračunati, upisana ne
			origin TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_episodes_section ON defense_episodes(section_code, started_at);`,
		`CREATE INDEX IF NOT EXISTS idx_episodes_station ON defense_episodes(station_id, started_at);`,
		`CREATE INDEX IF NOT EXISTS idx_episodes_open ON defense_episodes(ended_at) WHERE ended_at IS NULL;`,
		// Ispravci arhivskih vrijednosti. Arhiva se ne dira — ona je obnovljiva
		// iz datoteka i mora ostati onakva kakvu su izvori dali. Ispravak je
		// ljudska odluka: stoji odvojeno, nosi tko i zašto, i pri čitanju se
		// stavlja preko arhive. Zato ide u operativnu bazu i sinkronizira se.
		`CREATE TABLE IF NOT EXISTS arhiva_ispravci (
			id TEXT PRIMARY KEY,
			letva TEXT NOT NULL,
			velicina TEXT NOT NULL,
			korak TEXT NOT NULL,
			vrijeme DATETIME NOT NULL,
			vrijednost REAL NOT NULL,
			staro REAL,
			razlog TEXT NOT NULL DEFAULT '',
			ispravio TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			UNIQUE(letva, velicina, korak, vrijeme)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ispravci_niz ON arhiva_ispravci(letva, velicina, korak, vrijeme);`,
		`CREATE TABLE IF NOT EXISTS arhiva_biljeske (
			id TEXT PRIMARY KEY,
			letva TEXT NOT NULL,
			velicina TEXT NOT NULL,
			korak TEXT NOT NULL,
			vrijeme DATETIME NOT NULL,
			vrsta TEXT NOT NULL DEFAULT '',
			tekst TEXT NOT NULL DEFAULT '',
			tko TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			UNIQUE(letva, velicina, korak, vrijeme)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_biljeske_niz ON arhiva_biljeske(letva, velicina, korak, vrijeme);`,
		`CREATE TABLE IF NOT EXISTS reading_follows (
			gauge_key TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);`,

		// Vidljivost modula: pravilo po ulozi i iznimka po računu
		`CREATE TABLE IF NOT EXISTS role_modules (
			role TEXT PRIMARY KEY,
			modules TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS user_modules (
			user_id TEXT PRIMARY KEY,
			shown TEXT NOT NULL DEFAULT '',
			hidden TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,

		// Popis lokacija izvršenja usluga: što se u području održava iz A.02 i
		// pod kojom kategorijom. Lokacija je voda ili nasip iz registra.
		`CREATE TABLE IF NOT EXISTS maintained_waters (
			id TEXT PRIMARY KEY,
			area_id INTEGER NOT NULL REFERENCES areas(id),
			program TEXT NOT NULL DEFAULT 'A.02',
			watercourse_code TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			seq TEXT NOT NULL DEFAULT '',
			water_order TEXT NOT NULL DEFAULT '',
			water_group TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,

		// Stavke radova održavanja po području: opis i jedinica, bez cijene.
		// Dnevnik održavanja bilježi rad po njima.
		`CREATE TABLE IF NOT EXISTS work_items (
			id TEXT PRIMARY KEY,
			area_id INTEGER NOT NULL REFERENCES areas(id),
			number TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL,
			unit TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			sort_order INTEGER NOT NULL DEFAULT 0,
			origin TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		// Građevinski dnevnici: naslovnica, dnevni listovi i upisi
		`CREATE TABLE IF NOT EXISTS journals (
			id TEXT PRIMARY KEY,
			area_id INTEGER NOT NULL REFERENCES areas(id),
			kind TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			year INTEGER NOT NULL DEFAULT 0,
			contract TEXT NOT NULL DEFAULT '',
			reconstruction INTEGER NOT NULL DEFAULT 0,
			section_code TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			contractor TEXT NOT NULL DEFAULT '',
			contractor_lead TEXT NOT NULL DEFAULT '',
			contractor_lead_act TEXT NOT NULL DEFAULT '',
			supervisor TEXT NOT NULL DEFAULT '',
			supervisor_act TEXT NOT NULL DEFAULT '',
			supervisor_deputy TEXT NOT NULL DEFAULT '',
			chief_supervisor TEXT NOT NULL DEFAULT '',
			investor TEXT NOT NULL DEFAULT '',
			started_at DATETIME,
			ended_at DATETIME,
			latitude REAL,
			longitude REAL,
			gauges TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			channel TEXT NOT NULL DEFAULT '',
			dezurni_id TEXT NOT NULL DEFAULT '',
			dezurni_ime TEXT NOT NULL DEFAULT '',
			dezurni_od DATETIME,
			zakljucio_id TEXT NOT NULL DEFAULT '',
			zakljucio TEXT NOT NULL DEFAULT '',
			zakljuceno_at DATETIME,
			ovjereni_zapisi TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS journal_sheets (
			id TEXT PRIMARY KEY,
			journal_id TEXT NOT NULL REFERENCES journals(id) ON DELETE CASCADE,
			number INTEGER NOT NULL DEFAULT 0,
			date TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			conditions TEXT NOT NULL DEFAULT '',
			temperature REAL,
			wind_from REAL,
			wind_to REAL,
			pressure REAL,
			precipitation REAL,
			weather_source TEXT NOT NULL DEFAULT '',
			water_levels TEXT NOT NULL DEFAULT '',
			vodostaji_programa TEXT NOT NULL DEFAULT '',
			rating INTEGER NOT NULL DEFAULT 0,
			rating_note TEXT NOT NULL DEFAULT '',
			staff TEXT NOT NULL DEFAULT '',
			machines TEXT NOT NULL DEFAULT '',
			contractor_confirmed_by TEXT NOT NULL DEFAULT '',
			contractor_confirmed_at DATETIME,
			supervisor_confirmed_by TEXT NOT NULL DEFAULT '',
			supervisor_confirmed_at DATETIME,
			created_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS journal_entries (
			id TEXT PRIMARY KEY,
			happened_at DATETIME,
			reported_by TEXT NOT NULL DEFAULT '',
			podrucje INTEGER,
			uloga_davatelja TEXT NOT NULL DEFAULT '',
			davatelj_id TEXT NOT NULL DEFAULT '',
			davatelj TEXT NOT NULL DEFAULT '',
			odgovor TEXT NOT NULL DEFAULT '',
			odgovor_napomena TEXT NOT NULL DEFAULT '',
			odgovor_at DATETIME,
			journal_id TEXT NOT NULL REFERENCES journals(id) ON DELETE CASCADE,
			sheet_id TEXT NOT NULL DEFAULT '',
			number INTEGER NOT NULL DEFAULT 0,
			date TEXT NOT NULL,
			kind TEXT NOT NULL,
			side TEXT NOT NULL DEFAULT '',
			maintained_water_id TEXT NOT NULL DEFAULT '',
			section_code TEXT NOT NULL DEFAULT '',
			place TEXT NOT NULL DEFAULT '',
			work_item_id TEXT NOT NULL DEFAULT '',
			text TEXT NOT NULL DEFAULT '',
			hours REAL,
			due_date TEXT,
			status TEXT NOT NULL DEFAULT '',
			parent_id TEXT NOT NULL DEFAULT '',
			voided INTEGER NOT NULL DEFAULT 0,
			void_reason TEXT NOT NULL DEFAULT '',
			voided_by TEXT NOT NULL DEFAULT '',
			user_id TEXT NOT NULL DEFAULT '',
			user_name TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS journal_izvornici (
			journal_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_journals_area ON journals(area_id);`,
		`CREATE INDEX IF NOT EXISTS idx_journal_sheets_journal ON journal_sheets(journal_id, date);`,
		`CREATE INDEX IF NOT EXISTS idx_journal_entries_journal ON journal_entries(journal_id, date);`,
		`CREATE INDEX IF NOT EXISTS idx_journal_entries_water ON journal_entries(maintained_water_id);`,

		`CREATE INDEX IF NOT EXISTS idx_maintained_waters_area ON maintained_waters(area_id);`,
		`CREATE INDEX IF NOT EXISTS idx_maintained_waters_water ON maintained_waters(watercourse_code);`,
		`CREATE INDEX IF NOT EXISTS idx_work_items_area ON work_items(area_id);`,

		`CREATE INDEX IF NOT EXISTS idx_users_username ON users(username);`,
		`CREATE INDEX IF NOT EXISTS idx_duties_user ON duties(user_id);`,
		`CREATE INDEX IF NOT EXISTS idx_duties_sector ON duties(sector_id);`,
		`CREATE INDEX IF NOT EXISTS idx_duties_area ON duties(area_id);`,
		`CREATE INDEX IF NOT EXISTS idx_duties_active ON duties(is_active);`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);`,
		`CREATE INDEX IF NOT EXISTS idx_sync_log_created ON sync_log(created_at);`,
		`CREATE INDEX IF NOT EXISTS idx_sections_area ON sections(area_id);`,
		`CREATE INDEX IF NOT EXISTS idx_sections_sector ON sections(sector_id);`,
		`CREATE INDEX IF NOT EXISTS idx_municipalities_county ON municipalities(county_id);`,
		`CREATE INDEX IF NOT EXISTS idx_settlements_municipality ON settlements(municipality_id);`,
		`CREATE INDEX IF NOT EXISTS idx_settlements_county ON settlements(county_id);`,
		`CREATE INDEX IF NOT EXISTS idx_sec_terr_section ON section_territories(section_code);`,
		`CREATE INDEX IF NOT EXISTS idx_sec_terr_muni ON section_territories(municipality_id);`,
		`CREATE INDEX IF NOT EXISTS idx_stations_code ON stations(code);`,
		`CREATE INDEX IF NOT EXISTS idx_stations_watercourse ON stations(watercourse);`,
		`CREATE INDEX IF NOT EXISTS idx_sec_stat_section ON section_stations(section_code);`,
		`CREATE INDEX IF NOT EXISTS idx_sec_stat_station ON section_stations(station_id);`,
		`CREATE INDEX IF NOT EXISTS idx_watercourses_name ON watercourses(name);`,
	}

	// Tablice i knjiga verzija (svaki upis u sinkroniziranu tablicu ostavlja
	// verziju) nastaju u jednoj transakciji
	if err := izvediShemu(database, append(queries, ledger.Schema)); err != nil {
		return err
	}

	return redom(database, migrateSchema, dodajSateAgregata, dodajKotuOcitanja)
}

// izvediShemu izvodi naredbe sheme u jednoj transakciji. Nova baza ima
// dvjestotinjak naredbi, a uz trajni upis (TrajniUpis) svaka zasebna
// transakcija je jedno spuštanje na disk, na Linuxu i Windowsu po nekoliko
// milisekundi. BEGIN IMMEDIATE odmah traži pravo pisanja, pa drugi program
// koji u isto vrijeme piše u bazu pričeka (busy_timeout). Obična transakcija
// koja je već čitala shemu pala bi tada usred nadogradnje.
func izvediShemu(database *sql.DB, naredbe []string) error {
	ctx := context.Background()
	veza, err := database.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = veza.Close() }() //nolint:errcheck // veza se samo vraća u bazen; ishod sheme već je javljen
	if _, err := veza.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	for _, q := range naredbe {
		if _, err := veza.ExecContext(ctx, q); err != nil {
			_, _ = veza.ExecContext(ctx, `ROLLBACK`) // javlja se greška naredbe sheme, koja je uzrok
			return fmt.Errorf("greška pri shemi (%s): %w", q, err)
		}
	}
	_, err = veza.ExecContext(ctx, `COMMIT`)
	return err
}

// renamedColumns su stupci preimenovani nakon što su baze već postojale
var renamedColumns = []struct {
	table, from, to string
}{
	// opis dionice nije vodotok — vodotok je watercourse_code
	{"sections", "watercourse", "description"},
}

// migrateSchema dodaje stupce koji su uvedeni nakon što je baza već stvorena.
//
// CREATE TABLE IF NOT EXISTS ne mijenja postojeću tablicu, a baze žive na
// terenskim laptopima koji se ne stvaraju iznova — bez ovoga bi stara baza
// pucala na prvom upitu koji traži novi stupac.
func migrateSchema(database *sql.DB) error {
	// Izmjene knjige na mjestu ne diraju potpisane verzije, jer bi im potpis
	// prestao vrijediti (Odluke (26. 11. 2026.), 11). Prvi upisi niže idu
	// prije dodavanja stupaca; knjiga otprije potpisa nema stupca potpis, a
	// ni potpisanih verzija, pa joj uvjet ne treba.
	uKnjigu := upitiKnjige(database)
	// "Arhivirana" prijava preimenovana je u "riješena": arhiviranje u smislu
	// repozitorija događa se objavom, a ovo je rukovoditeljevo zatvaranje
	// predmeta. Stanje i polja mijenjaju se u tablici, u podacima i u knjizi
	// verzija (isti version_id), jednom.
	// Vodočuvarski listovi, zadaci i njihovi izvornici otprije kanala: dobiju
	// kanal "vodocuvarski/područje/godina", pa dnevnik jednog područja više
	// ne putuje na svaki čvor u mreži.
	for _, q := range []string{
		`UPDATE record_versions SET channel = (SELECT 'vodocuvarski/' || l.area_id || '/' || substr(l.datum, 1, 4)
			FROM vodocuvarski_listovi l WHERE l.id = record_versions.entity_id)
		 WHERE entity = 'vodocuvarski_listovi' AND channel = '' AND potpis = ''
		   AND EXISTS (SELECT 1 FROM vodocuvarski_listovi l WHERE l.id = record_versions.entity_id AND l.area_id > 0)`,
		`UPDATE record_versions SET channel = (SELECT 'vodocuvarski/' || l.area_id || '/' || substr(l.datum, 1, 4)
			FROM vodocuvarski_listovi l WHERE l.id = record_versions.entity_id)
		 WHERE entity = 'vodocuvarski_izvornici' AND channel = '' AND potpis = ''
		   AND EXISTS (SELECT 1 FROM vodocuvarski_listovi l WHERE l.id = record_versions.entity_id AND l.area_id > 0)`,
		`UPDATE record_versions SET channel = (SELECT 'vodocuvarski/' || z.area_id || '/' || substr(coalesce(nullif(z.za, ''), z.zadano_at), 1, 4)
			FROM vodocuvarski_zadaci z WHERE z.id = record_versions.entity_id)
		 WHERE entity = 'vodocuvarski_zadaci' AND channel = '' AND potpis = ''
		   AND EXISTS (SELECT 1 FROM vodocuvarski_zadaci z WHERE z.id = record_versions.entity_id AND z.area_id > 0)`,
	} {
		if _, err := database.Exec(uKnjigu(q)); err != nil {
			return fmt.Errorf("kanal vodočuvarskog dnevnika: %w", err)
		}
	}

	// Prijave otprije kanala: verzije dobiju kanal "prijave/područje/godina"
	// iz tablice, da ih pretplata može birati kao dnevnike. Zapis čiji se
	// sadržaj ne da pročitati preskače se: bez toga program ne bi krenuo.
	for _, q := range []string{
		`UPDATE record_versions SET channel = (SELECT 'prijave/' || p.area_id || '/' || substr(p.datum, 1, 4) FROM prijave p WHERE p.id = record_versions.entity_id)
		 WHERE entity IN ('prijave', 'prijave_izvornici') AND channel = '' AND potpis = ''
		   AND EXISTS (SELECT 1 FROM prijave p WHERE p.id = record_versions.entity_id AND p.area_id > 0)`,
		`UPDATE prijave SET status = 'RIJESENA' WHERE status = 'ARHIVIRANA'`,
		`UPDATE prijave SET podaci = json_remove(json_set(podaci,
			'$.rijesio_id', json_extract(podaci, '$.arhivirao_id'),
			'$.rijesio', json_extract(podaci, '$.arhivirao'),
			'$.rijeseno_at', json_extract(podaci, '$.arhivirano_at')),
			'$.arhivirao_id', '$.arhivirao', '$.arhivirano_at')
		 WHERE CASE WHEN json_valid(podaci) THEN json_extract(podaci, '$.arhivirao_id') END IS NOT NULL`,
		`UPDATE record_versions SET payload = json_set(payload, '$.status', 'RIJESENA')
		 WHERE entity = 'prijave' AND potpis = '' AND CASE WHEN json_valid(payload) THEN json_extract(payload, '$.status') END = 'ARHIVIRANA'`,
		`UPDATE record_versions SET payload = json_remove(json_set(payload,
			'$.rijesio_id', json_extract(payload, '$.arhivirao_id'),
			'$.rijesio', json_extract(payload, '$.arhivirao'),
			'$.rijeseno_at', json_extract(payload, '$.arhivirano_at')),
			'$.arhivirao_id', '$.arhivirao', '$.arhivirano_at')
		 WHERE entity = 'prijave' AND potpis = '' AND CASE WHEN json_valid(payload) THEN json_extract(payload, '$.arhivirao_id') END IS NOT NULL`,
	} {
		if _, err := database.Exec(uKnjigu(q)); err != nil {
			return fmt.Errorf("prijave: arhivirana u riješena: %w", err)
		}
	}
	// Fotografije prijava otprije spremišta sadržaja stoje u tablici; skloni
	// se, a program ih pri pokretanju preseli (repository.PreseliSadrzaj).
	if ima, err := columnExists(database, "prijave_slike", "slika"); err != nil {
		return err
	} else if ima {
		if _, err := database.Exec(`ALTER TABLE prijave_slike RENAME TO prijave_slike_stari`); err != nil {
			return fmt.Errorf("fotografije prijava u spremište: %w", err)
		}
	}

	// Izvornici otprije spremišta sadržaja nose PDF u tablici; takva se
	// tablica skloni pod starim imenom, a program pri pokretanju preseli
	// bajtove u spremište (repository.PreseliIzvornike).
	for _, t := range []struct{ tablica, kljuc, vrijeme string }{
		{"prijave_izvornici", "prijava_id", "updated_at"},
		{"vodocuvarski_izvornici", "list_id", "updated_at"},
		{"journal_izvornici", "journal_id", "updated_at"},
		{"akti_izvornici", "akt_id", "created_at"},
	} {
		imaPDF, err := columnExists(database, t.tablica, "pdf")
		if err != nil {
			return err
		}
		if !imaPDF {
			continue
		}
		for _, q := range []string{
			fmt.Sprintf(`ALTER TABLE %s RENAME TO %s_stari`, t.tablica, t.tablica),
			fmt.Sprintf(`CREATE TABLE %s (
				%s TEXT PRIMARY KEY,
				otisak TEXT NOT NULL,
				bajtova INTEGER NOT NULL DEFAULT 0,
				vrsta TEXT NOT NULL DEFAULT 'application/pdf',
				sazetak TEXT NOT NULL DEFAULT '',
				%s DATETIME NOT NULL
			)`, t.tablica, t.kljuc, t.vrijeme),
		} {
			if _, err := database.Exec(q); err != nil {
				return fmt.Errorf("izvornici %s u spremište: %w", t.tablica, err)
			}
		}
	}
	for _, r := range renamedColumns {
		oldExists, err := columnExists(database, r.table, r.from)
		if err != nil {
			return err
		}
		newExists, err := columnExists(database, r.table, r.to)
		if err != nil {
			return err
		}
		if !oldExists || newExists {
			continue
		}
		stmt := fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s", r.table, r.from, r.to)
		if _, err := database.Exec(stmt); err != nil {
			return fmt.Errorf("greška pri preimenovanju stupca %s.%s: %w", r.table, r.from, err)
		}
	}

	added := []struct {
		table, column, definition string
	}{
		{"prijave_gresaka", "slika_otisak", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "slika_bajtova", "INTEGER NOT NULL DEFAULT 0"},
		{"prijave_gresaka", "slika_vrsta", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "slika_istekla", "INTEGER NOT NULL DEFAULT 0"},
		{"prijave_gresaka", "u_pomoci", "INTEGER NOT NULL DEFAULT 0"},
		{"prijave_gresaka", "pitanje_za_objavu", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "odgovor_za_objavu", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "tema_objave", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "objavio", "TEXT NOT NULL DEFAULT ''"},
		{"prijave_gresaka", "objavljeno_at", "DATETIME"},
		{"stations", "watercourse_source", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_source", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_baltic", "REAL"},
		{"stations", "zero_datum_baltic_system", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_baltic_source", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_method", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_survey_date", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_document_date", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "watercourse_code", "TEXT NOT NULL DEFAULT ''"},
		{"sections", "watercourse_code", "TEXT NOT NULL DEFAULT ''"},
		{"sections", "bank", "TEXT NOT NULL DEFAULT ''"},
		{"sections", "rkm_from", "REAL"},
		{"sections", "rkm_to", "REAL"},
		{"watercourses", "origin", "TEXT NOT NULL DEFAULT ''"},
		{"watercourses", "notes", "TEXT NOT NULL DEFAULT ''"},
		{"watercourses", "geometry", "TEXT NOT NULL DEFAULT ''"},
		{"journal_sheets", "label", "TEXT NOT NULL DEFAULT ''"},
		// tekst vodostaja koji je program sam upisao; prazno na starim
		// listovima, pa su njihovi vodostaji ručni
		{"journal_sheets", "vodostaji_programa", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "side", "TEXT NOT NULL DEFAULT ''"},
		// Dnevnik COP-a bilježi dvije stvari koje građevinski ne treba.
		//
		// Kad se dogodilo naspram kad je upisano: u zapisniku se u 07:15 upisuje
		// vodostaj od 07:00, i oba su vremena dokazna. Jedno vrijeme briše
		// razliku između "javio odmah" i "javio sat kasnije".
		//
		// Tko je javio naspram tko je upisao: stupac s imenom u starim
		// dnevnicima najčešće je onaj tko je javio, ne dežurni koji piše — "Sa
		// porte javljaju", "Javorović iz Glavnog centra javio". Spojeno u jedno
		// polje, odgovornost se pripiše onome tko je držao olovku.
		{"journal_entries", "happened_at", "DATETIME"},
		{"journal_entries", "reported_by", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "podrucje", "INTEGER"},
		// Nalog u obrani nosi i ulogu onoga tko ga je dao (Odluke
		// (22. 11. 2026.)): u dnevnik A.02 tada pišu i rukovoditelji dionica
		// i uprava, ne samo ovlaštenik za praćenje ugovora.
		{"journal_entries", "uloga_davatelja", "TEXT NOT NULL DEFAULT ''"},
		// Primljeni nalog: izvođač upisuje tko mu je dao nalog, a davatelj ga
		// potvrđuje ili javlja da nije tako rečeno (Odluke (22. 11. 2026.)).
		{"journal_entries", "davatelj_id", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "davatelj", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "odgovor", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "odgovor_napomena", "TEXT NOT NULL DEFAULT ''"},
		{"journal_entries", "odgovor_at", "DATETIME"},
		{"maintained_waters", "program", "TEXT NOT NULL DEFAULT 'A.02'"},
		{"sections", "description_custom", "INTEGER NOT NULL DEFAULT 0"},
		{"sections", "length_km", "REAL"},
		{"sections", "embankment_km", "REAL"},
		{"journals", "reconstruction", "INTEGER NOT NULL DEFAULT 0"},
		{"journals", "zakljucio_id", "TEXT NOT NULL DEFAULT ''"},
		{"journals", "zakljucio", "TEXT NOT NULL DEFAULT ''"},
		{"journals", "zakljuceno_at", "DATETIME"},
		{"journals", "ovjereni_zapisi", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "area_id", "INTEGER NOT NULL DEFAULT 0"},
		{"mts_promet", "structure_id", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "mjesto", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "prema_skladiste_id", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "prema_area_id", "INTEGER NOT NULL DEFAULT 0"},
		{"mts_promet", "prema_section_code", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "prema_structure_id", "TEXT NOT NULL DEFAULT ''"},
		{"mts_promet", "prema_mjesto", "TEXT NOT NULL DEFAULT ''"},
		{"mts_skladista", "kratko_ime", "TEXT NOT NULL DEFAULT ''"},
		{"users", "last_login_at", "DATETIME"},
		{"sessions", "viewing_as", "TEXT"},
		// Otisak sažetka lozinke s kojim je sesija otvorena: kad lozinka
		// stigne promijenjena s drugog računala, sesija prestaje
		// (repository.OtisakLozinke). Sesija bez otiska, otprije stupca, ne
		// vrijedi, pa se nakon nadogradnje svi jednom ponovno prijave.
		{"sessions", "lozinka_otisak", "TEXT NOT NULL DEFAULT ''"},
		{"sections", "parts", "TEXT NOT NULL DEFAULT '[]'"},
		{"users", "short_mobile", "TEXT"},
		{"record_versions", "channel", "TEXT NOT NULL DEFAULT ''"},
		// Potpis autora verzije, ključ kojim je potpisana i kad je verzija
		// primljena (ledger.Schema). Stare verzije ostaju bez potpisa i bez
		// vremena primanja; nijedan postojeći bajt knjige se ne mijenja.
		{"record_versions", "potpis", "TEXT NOT NULL DEFAULT ''"},
		{"record_versions", "kljuc_autora", "TEXT NOT NULL DEFAULT ''"},
		{"record_versions", "primljeno", "DATETIME"},
		{"sectors", "level", "INTEGER NOT NULL DEFAULT 2"},
		{"sectors", "vgo_phone", "TEXT NOT NULL DEFAULT ''"},
		{"subscriptions", "razina", "TEXT NOT NULL DEFAULT 'sve'"},
		{"vodocuvarski_listovi", "rekonstrukcija", "INTEGER NOT NULL DEFAULT 0"},
		{"vodocuvarski_listovi", "izvor", "TEXT NOT NULL DEFAULT ''"},
		{"vodocuvarski_zadaci", "izvor", "TEXT NOT NULL DEFAULT ''"},
		{"vodocuvarski_zadaci", "obilazak", "TEXT NOT NULL DEFAULT ''"},
		{"vodocuvarski_listovi", "prilozi", "TEXT NOT NULL DEFAULT '[]'"},
		{"subscriptions", "drzi_dana", "INTEGER NOT NULL DEFAULT 0"},
		{"areas", "vgi_phone", "TEXT NOT NULL DEFAULT ''"},
		// adresa ispostave te adresa, telefon i e-pošta podcentra, za
		// zaglavlje akata koje potpisuje rukovoditelj branjenog područja
		{"areas", "vgi_address", "TEXT NOT NULL DEFAULT ''"},
		{"areas", "subcenter_address", "TEXT NOT NULL DEFAULT ''"},
		{"areas", "subcenter_phone", "TEXT NOT NULL DEFAULT ''"},
		{"areas", "subcenter_email", "TEXT NOT NULL DEFAULT ''"},
		{"municipalities", "email", "TEXT NOT NULL DEFAULT ''"},
		{"municipalities", "phone", "TEXT NOT NULL DEFAULT ''"},
		{"municipalities", "website", "TEXT NOT NULL DEFAULT ''"},
		{"counties", "website", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "zero_datum_history", "TEXT NOT NULL DEFAULT '[]'"},
		// Vlastite ograde uz nizove iz arhive. Izdavačeva stoji uz sam niz i
		// dolazi s paketom; ova je naša i putuje knjigom verzija.
		{"stations", "ograde_niza", "TEXT NOT NULL DEFAULT '[]'"},
		{"stations", "extremes", "TEXT NOT NULL DEFAULT '[]'"},
		{"arhiva_biljeske", "vrsta", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "vrsta_biljeske", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "return_levels", "TEXT NOT NULL DEFAULT '[]'"},
		{"readings", "quality", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "derived_from", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "method", "TEXT NOT NULL DEFAULT ''"},
		{"defense_episodes", "declared_by", "TEXT NOT NULL DEFAULT ''"},
		{"defense_episodes", "basis", "TEXT NOT NULL DEFAULT ''"},
		{"defense_episodes", "threshold_at", "DATETIME"},
		{"defense_episodes", "ended_by", "TEXT NOT NULL DEFAULT ''"},
		{"areas", "direct_to_sector", "INTEGER NOT NULL DEFAULT 0"},
		{"vodocuvarski_zadaci", "za", "TEXT NOT NULL DEFAULT ''"},
		{"vodocuvarski_listovi", "upisi", "TEXT NOT NULL DEFAULT '[]'"},
		{"vodocuvarski_listovi", "prijave", "TEXT NOT NULL DEFAULT '[]'"},
		{"areas", "latitude", "REAL NOT NULL DEFAULT 0"},
		{"areas", "longitude", "REAL NOT NULL DEFAULT 0"},
		{"org_terms", "org_name", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "level1_unit", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "level1_center", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "level1_center_short", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "sector_office_short", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "center_short", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "area_office_short", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "logo_mime", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "logo", "BLOB"},
		{"org_terms", "login_info", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "role_labels", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "org_legal_form", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "org_registry_no", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "org_tax_id", "TEXT NOT NULL DEFAULT ''"},
		{"org_terms", "pomoc", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "channel", "TEXT NOT NULL DEFAULT ''"},
		// Izdanje arhive u koje je očitanje uloženo. Prazno dok nije uloženo.
		// Uloženo očitanje prestaje se sinkronizirati i smije se zaboraviti —
		// isto stoji u arhivi, u 48 bajta umjesto 1.360.
		{"readings", "izdanje", "TEXT NOT NULL DEFAULT ''"},
		// temperatura vode i izmjereni protok uz očitanje vodostaja
		// veza letve s javnom stranicom vodostaji.voda.hr i satno preuzimanje
		{"watercourses", "extra_station_ids", "TEXT NOT NULL DEFAULT ''"},
		// red vode (I, II, III, IV) po ugovoru o održavanju; prazno kad nije upisan
		{"watercourses", "red", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "javni_url", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "javni_uvoz", "INTEGER NOT NULL DEFAULT 0"},
		// Letva koja nema javnu stranicu čita se s telemetrije: šifra njezine
		// postaje ondje i sklopka koja to uključuje.
		{"stations", "telemetrija_site", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "telemetrija_uvoz", "INTEGER NOT NULL DEFAULT 0"},
		// Oznaka „kota u cm n. m.”: letva akumulacije vodi kotu vodnog lica,
		// pa ima raspon kote umjesto raspona vodostaja (Odluke (8. 10.
		// 2026.), pitanje 21). Tri letve akumulacija HEP-a označava popravak
		// podataka letve-akumulacija-kota, kroz knjigu verzija.
		{"stations", "kota_nm", "INTEGER NOT NULL DEFAULT 0"},
		// Letva je na akumulaciji ili retenciji, pa se vodostaj smije upisati
		// i kao kota vode u m n. J. m. (Odluke (28. 12. 2026.)).
		{"stations", "akumulacija_retencija", "INTEGER NOT NULL DEFAULT 0"},
		// Sektori i branjena područja koji letvu prate, uz one preko
		// njezinih dionica: šifre sektora i brojevi područja odvojeni
		// zarezom (Odluke (8. 10. 2026.), pitanja 8 i 9).
		{"stations", "prate_sektori", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "prate_podrucja", "TEXT NOT NULL DEFAULT ''"},
		// Umjerenje mjernog uređaja: uređaj = odsječak + nagib · letva
		// (Odluke (23. 11. 2026.)), kad uređaj krivo mjeri promjenu.
		{"stations", "umjerenje_odsjecak", "REAL"},
		{"stations", "umjerenje_nagib", "REAL"},
		// Povijest postaje, opis same letve i dan kad je počela raditi. To
		// stoji u dokumentaciji službe, a iz niza se ne vidi: zamjena
		// limnigrafa ili premještanje letve ostave trag u podacima, a razlog
		// ostane izvan njih.
		{"stations", "povijest", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "opis_vodokaza", "TEXT NOT NULL DEFAULT ''"},
		{"stations", "datum_osnivanja", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "temp_c", "REAL"},
		{"readings", "flow_m3s", "REAL"},
		{"akti", "u_zamjeni", "INTEGER NOT NULL DEFAULT 0"},
		{"akti", "uvod", "TEXT NOT NULL DEFAULT ''"},
		// ustava ima letvu s obje strane; station_id je uzvodna ili jedina
		{"structures", "station_down_id", "TEXT NOT NULL DEFAULT ''"},
		// GeoJSON objekta: crta nasipa sa stacionažom, točka crpne stanice
		{"structures", "geometry", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "zavrsno", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "poveznice", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "potpis", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "kljuc_cvora", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "prekida_akt_id", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "izvan_snage", "TEXT NOT NULL DEFAULT ''"},
		{"akti", "rucno", "TEXT NOT NULL DEFAULT ''"},
		// poništenje ovjerenog akta (JSON): tko, kada, zašto, potpis
		{"akti", "storno", "TEXT NOT NULL DEFAULT ''"},
		// izričite potvrde uz akt (JSON): što je program pitao, tko je
		// potvrdio i kada (Odluke (8. 10. 2026.), pitanje 17)
		{"akti", "potvrde", "TEXT NOT NULL DEFAULT ''"},
		// izvori popisa primatelja koji se nisu dali pročitati i dionice bez
		// teritorija (JSON) (Odluke (8. 10. 2026.), pitanje 19)
		{"akti", "upozorenja_primatelja", "TEXT NOT NULL DEFAULT ''"},
		// zamjene skena ovjerenog akta (JSON): stari i novi sken, tko, kada
		// i zašto
		{"akti", "zamjene_skena", "TEXT NOT NULL DEFAULT ''"},
		// obrana od leda (Državni plan, XXII.–XXIV.): naslov i tekst akta o
		// ledu, osnova razdoblja obrane „ledene pojave”
		{"akti", "led", "INTEGER NOT NULL DEFAULT 0"},
		// napomena nacrta uz vodostaj iz očitanja kad mjerni uređaj možda
		// nije ispravan (Odluke (23. 12. 2026.)); ne ulazi u tekst akta
		{"akti", "vodostaj_napomena", "TEXT NOT NULL DEFAULT ''"},
		// kodovi ovjera koje rješenje sukoba oznake obuhvaća (JSON): isti
		// nacrt ovjeren na dva čvora jedan je akt s dvije ovjere (Odluke
		// (8. 10. 2026.), pitanje 4)
		{"akti_rjesenja_oznaka", "kodovi", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "temp_note", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "flow_method", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "flow_note", "TEXT NOT NULL DEFAULT ''"},
		// vodostaj kako ga je poslao mjerni uređaj, kad je očitanje ispravljeno
		// po ručnom (models.Reading.SirovoCm)
		{"readings", "sirovo_cm", "INTEGER"},
		{"readings", "rain_mm", "REAL"},
		{"journals", "channel", "TEXT NOT NULL DEFAULT ''"},
		{"journals", "dezurni_id", "TEXT NOT NULL DEFAULT ''"},
		{"journals", "dezurni_ime", "TEXT NOT NULL DEFAULT ''"},
		{"journals", "dezurni_od", "DATETIME"},
		{"dezurstva", "podrucje", "INTEGER"},
		{"dezurstva", "potvrdio", "TEXT NOT NULL DEFAULT ''"},
		{"dezurstva", "potvrdeno_at", "DATETIME"},
		// Meteorološke postaje: uz izvedene točke iz reanalize i prave
		// kišomjere, s izvorom, šifrom postaje kod izvora i korakom mjerenja
		{"kisomjeri", "vrsta", "TEXT NOT NULL DEFAULT 'izvedeni'"},
		{"kisomjeri", "izvor", "TEXT NOT NULL DEFAULT ''"},
		{"kisomjeri", "izvor_sifra", "TEXT NOT NULL DEFAULT ''"},
		{"kisomjeri", "korak", "TEXT NOT NULL DEFAULT ''"},
		// Letva uz koju stvarni kišomjer stoji; kiša se upisuje uz njezino očitanje
		{"kisomjeri", "letva", "TEXT NOT NULL DEFAULT ''"},
		// Inačica programa na kojoj drugi čvor radi, kako ju je javio u
		// razmjeni; prazno = stariji program koji je ne javlja
		{"peer_sync", "program", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "gradnja", "TEXT NOT NULL DEFAULT ''"},
		// 1 kad je redak upisao program koji bilježi inačicu: tek tada
		// prazna inačica znači da je drugi čvor ne javlja
		{"peer_sync", "program_poznat", "INTEGER NOT NULL DEFAULT 0"},
		// Tailscale adrese drugog čvora (JSON) koje je on sam javio u
		// razmjeni; ostaju na ovom računalu i nikad ne idu u knjigu
		{"peer_sync", "tailscale", "TEXT NOT NULL DEFAULT ''"},
		// Račun sustava koji šalje e-poštu (PIN prijave izvana) treba i
		// adresu pošiljatelja, jer ime za prijavu nije adresa; neispravan_od
		// je trenutak kad je poslužitelj odbio lozinku, i do nove lozinke se
		// njime više ne šalje (inače bi pokušaji zaključali račun domene)
		{"racuni_sustava", "adresa", "TEXT NOT NULL DEFAULT ''"},
		{"racuni_sustava", "neispravan_od", "DATETIME"},
		// Privremeno imenovanje: zadani datum, istek s prestankom redovne i
		// izvanredne obrane i dužnost privremene uprave iz koje je
		// dodijeljeno; expires_at ostaje stvarni istek
		{"duties", "rok", "DATETIME"},
		{"duties", "istece_s_obranom", "INTEGER NOT NULL DEFAULT 0"},
		{"duties", "ovisi_o", "TEXT NOT NULL DEFAULT ''"},
		// Zašto PIN prijave na čekanju nije poslan (oznaka), da stranica s
		// upisom koda i nakon krivog unosa nudi novi PIN kad ima smisla
		{"prijave_na_cekanju", "razlog", "TEXT NOT NULL DEFAULT ''"},
		// otisak lozinke koju je prijava na čekanju provjerila; prijava bez
		// njega, otprije stupca, ne prolazi (DrugiKorak.korisnikPrijave)
		{"prijave_na_cekanju", "lozinka_otisak", "BLOB"},
		// Adresa e-pošte koju je globalni administrator potvrdio za PIN
		// prijave izvana i izvan dopuštene domene (djelatnici tvrtki
		// izvođača), tko i kada; vrijedi samo dok je jednaka adresi računa
		{"memberships", "primatelj", "TEXT NOT NULL DEFAULT ''"},
		{"opozivi", "potpisnik", "TEXT NOT NULL DEFAULT ''"},
		{"opozivi", "potpis", "TEXT NOT NULL DEFAULT ''"},
		{"users", "pin_adresa_potvrdena", "TEXT NOT NULL DEFAULT ''"},
		{"users", "pin_adresa_potvrdio", "TEXT NOT NULL DEFAULT ''"},
		{"users", "pin_adresa_potvrdena_kad", "DATETIME"},
		// Odlazak iz službe (mirovina, odlazak, premještaj, drugo) i dan
		// odlaska: račun ostaje s isključenom prijavom, bez zaduženja
		{"users", "odlazak", "TEXT NOT NULL DEFAULT ''"},
		{"users", "odlazak_dan", "DATETIME"},
		// Vrijeme prvog punjenja uz popis privremenih lozinki; popis bez
		// njega dobije ga pri pokretanju (db.IstekniPocetneLozinke)
		{"pocetne_lozinke_cekaju", "napunjeno", "DATETIME"},
		// Otisak lozinke računa uz spremljenu lozinku sandučića e-pošte;
		// zapise otprije popunjava (ili briše) AktService.PopuniOtiskeSanducica
		// pri pokretanju čvora, jer otisak traži ključ čvora
		{"posta_racuni", "otisak_lozinke", "BLOB"},
		// Otisak poslužitelja e-pošte (način, adresa, port, domena) za koji je
		// lozinka spremljena; poslužitelju s drugim otiskom lozinka se ne
		// šalje, nego se zapis briše (posta.Postavke.Otisak). Prazan je kod
		// zapisa otprije; pri pokretanju čvora veže se uz poslužitelj koji je
		// tada upisan, a pri uporabi prazan otisak ne vrijedi.
		{"posta_racuni", "posluzitelj", "TEXT NOT NULL DEFAULT ''"},
		{"racuni_sustava", "posluzitelj", "TEXT NOT NULL DEFAULT ''"},
		// Trag predaje dnevnog izvješća dionice i sektora (JSON): prvo
		// vrijeme predaje, tko je predao i tko je mijenjao nakon predaje.
		// Izmjena predanog izvješća vraća ga u nacrt, pa se predaje ponovno.
		{"dnevna_izvjesca", "trag_predaje", "TEXT NOT NULL DEFAULT ''"},
		{"sektorska_izvjesca", "trag_predaje", "TEXT NOT NULL DEFAULT ''"},
		// Kad je vodočuvar zadnji put spremio svoj upis na dnevnom listu: po
		// tome nacrt s drugog čvora ne prepisuje njegov tekst
		{"vodocuvarski_listovi", "napisano_at", "DATETIME"},
		// Što je drugi čvor javio da razumije, kako je javio u granici
		// razmjene (razmjena/mogucnosti.go): oznake mogućnosti (JSON), vrste
		// zapisa sa shemama (JSON) i koliko zapisa kod njega čeka
		// nadogradnju; prazno = nije javio ništa ispravno (stariji program
		// to ne javlja), pa vrijedi razmjena/1
		{"peer_sync", "mogucnosti", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "vrste", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "ceka_nadogradnju", "INTEGER NOT NULL DEFAULT 0"},
		// 1 kad je redak upisao program koji pamti mogućnosti, nakon što je
		// granica stigla: tek tada prazne mogućnosti znače razmjena/1
		{"peer_sync", "mogucnosti_poznate", "INTEGER NOT NULL DEFAULT 0"},
		// Uloge koje je drugi čvor javio u granici (JSON: izdaje, preuzima),
		// samo za prikaz na Stanju razmjene (Odluke (30. 10. 2026.), 13);
		// prazno = nema nijednu ili ih stariji program ne javlja
		{"peer_sync", "uloge", "TEXT NOT NULL DEFAULT ''"},
		// karta bez interneta drugog čvora, iz znanja u razgovoru (samo prikaz)
		{"peer_sync", "karta", "TEXT NOT NULL DEFAULT ''"},
		// Adrese drugog računala koje je ovo računalo naučilo (JSON, adresa i
		// vrijeme zadnjeg uspjeha): ovo računalo nazvalo je tu adresu, a ne
		// ona njega, i druga strana je dokazala svoj ključ. Ostaju na ovom
		// računalu i nikad ne putuju, ni u knjigu ni u zapis računala (Odluke
		// (14. 10. 2026.), 2; peers/naucene_adrese.go)
		{"peer_sync", "adrese", "TEXT NOT NULL DEFAULT ''"},
		// Ime protokola mreže ([sync] protokol) pod kojim je ova baza ušla u
		// mrežu: kopirana mapa podataka s drugim imenom ne kreće
		// (peers.ProvjeriProtokolMreze). Do 0.0.39 sve su mreže bile „gocop”.
		{"network", "protokol", "TEXT NOT NULL DEFAULT 'gocop'"},
		// Kad je ovo računalo zadnji put spremilo šifriranu kopiju ključa
		// mreže (G9b, peers/kljuc_kopija.go); NULL: nikad. Lokalno.
		{"network", "kopija_kljuca", "DATETIME"},
		// Verzija računa ili dužnosti o kojoj je odlučilo ovo računalo
		// dok je držalo ključ mreže (repository/apply_potvrda_stanje.go)
		{"prava_vlastite", "kljucem", "INTEGER NOT NULL DEFAULT 0"},
		// Put zadnje razmjene s računalom (F1b, peers/put_razmjene.go): put
		// (razmjena.Put), je li adresa druge strane privatna (za naziv LAN
		// sync ili SERVER sync), RTT, otkad razmjena ide tim putem i zašto ne
		// ide boljim (razmjena.RazlogPuta). Brojači idu od put_od: razmjene,
		// uspjele i neuspjele, bajtovi razmjene i tko je zadnji zvao ('ovaj'
		// ili 'drugi'). Brojače pripreme WEB synca puni F3b; promjena puta ih
		// ne briše. Sve ostaje na ovom računalu, nikad u knjigu ni na žicu.
		{"peer_sync", "put", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "put_privatna", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "rtt_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "put_od", "DATETIME"},
		{"peer_sync", "put_razlog", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "put_pokusaji", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "put_uspjesi", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "put_neuspjesi", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "put_primljeno", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "put_poslano", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "zadnji_zvao", "TEXT NOT NULL DEFAULT ''"},
		{"peer_sync", "priprema_pokusaji", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "priprema_uspjesi", "INTEGER NOT NULL DEFAULT 0"},
		{"peer_sync", "priprema_neuspjesi", "INTEGER NOT NULL DEFAULT 0"},
		// koliko je zapornica ustave otvorena, u postocima
		{"readings", "gate_pct", "INTEGER"},
		// crpna stanica s ugrađenom ustavom (gravitacijsko upuštanje i ispuštanje)
		{"structures", "ima_ustavu", "INTEGER NOT NULL DEFAULT 0"},
		// ustava u sklopu crpne stanice
		{"structures", "u_sklopu_id", "TEXT NOT NULL DEFAULT ''"},
		// vodotok druge strane objekta i reverzibilna crpna stanica
		{"structures", "vodotok_druge_strane", "TEXT NOT NULL DEFAULT ''"},
		{"structures", "reverzibilna", "INTEGER NOT NULL DEFAULT 0"},
		// crpna stanica sa sifonom i najniži vodostaj za vakumiranje
		{"structures", "ima_sifon", "INTEGER NOT NULL DEFAULT 0"},
		{"structures", "sifon_min_cm", "INTEGER"},
		// broj agregata crpne stanice kad se ne vidi iz kapaciteta
		{"structures", "broj_agregata", "INTEGER NOT NULL DEFAULT 0"},
		// smjer rada crpne stanice: odvodnja, navodnjavanje ili oboje
		{"structures", "smjer_rada", "TEXT NOT NULL DEFAULT ''"},
		// Sektori i branjena područja koji objekt prate uz matično
		// područje, kao kod letve: šifre sektora i brojevi područja
		// odvojeni zarezom (Odluke (29. 11. 2026.), 3).
		{"structures", "prate_sektori", "TEXT NOT NULL DEFAULT ''"},
		{"structures", "prate_podrucja", "TEXT NOT NULL DEFAULT ''"},
		// objekt preko čijeg je očitanja upisan vodostaj letve
		// (models.Reading.PrekoObjekta, Odluke (29. 11. 2026.), 5)
		{"readings", "preko_objekta", "TEXT NOT NULL DEFAULT ''"},
		// ledena pojava uz očitanje i postotak površine pod ledom uz
		// ledohod (models.Reading.Led, LedPosto; plan prognoze leda, faza 2)
		{"readings", "led", "TEXT NOT NULL DEFAULT ''"},
		{"readings", "led_posto", "INTEGER"},
		// ključ pomoćnika smije upisivati (alati za upis na /mcp); zadano
		// samo čita. Tablica je lokalna, pa ni ovo ne ide u razmjenu.
		{"pomocnik_kljucevi", "upis", "INTEGER NOT NULL DEFAULT 0"},
		// trag ispravka preuzetih očitanja: stara vrijednost, oznaka potvrde
		// i očitanje, da se ispravak može vratiti (models.OdbacenaVrijednost)
		{"odbacena_ocitanja", "vrijednost", "REAL"},
		{"odbacena_ocitanja", "ispravak", "TEXT NOT NULL DEFAULT ''"},
		{"odbacena_ocitanja", "ocitanje", "TEXT NOT NULL DEFAULT ''"},
		// vrijednost mjernog uređaja prije ispravka vodostaja i je li
		// vodostaj vraćen: dok nije, očitanje je čovjekovo
		{"odbacena_ocitanja", "sirovo_cm", "INTEGER"},
		{"odbacena_ocitanja", "vraceno", "INTEGER NOT NULL DEFAULT 0"},
	}

	// Vrijednosti koje su promijenile ime nakon što su upisane
	dataFixups := []string{
		`UPDATE stations SET zero_datum_system = 'TRST' WHERE zero_datum_system = 'STARI'`,
		`UPDATE stations SET zero_datum_new_system = 'HVRS71' WHERE zero_datum_new_system = 'NOVI'`,
	}

	justAdded := map[string]bool{}
	for _, c := range added {
		exists, err := columnExists(database, c.table, c.column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", c.table, c.column, c.definition)
		if _, err := database.Exec(stmt); err != nil {
			return fmt.Errorf("greška pri dodavanju stupca %s.%s: %w", c.table, c.column, err)
		}
		justAdded[c.table+"."+c.column] = true
	}

	// Prijave otprije stupca: sesije su jedini trag, i to lokalni, pa svaki
	// čvor popunjava ono što je sam vidio. Samo jednom, u trenutku kad stupac
	// nastane — inače bi svako pokretanje vratilo trag koji je netko namjerno
	// obrisao, a stare sesije žive dulje od svoje valjanosti.
	if justAdded["users.last_login_at"] {
		if _, err := database.Exec(`
			UPDATE users SET last_login_at = (
				SELECT MAX(s.created_at) FROM sessions s WHERE s.user_id = users.id
			) WHERE EXISTS (SELECT 1 FROM sessions s WHERE s.user_id = users.id)`); err != nil {
			return fmt.Errorf("greška pri popunjavanju zadnjih prijava: %w", err)
		}
	}

	// Dunav je prije uvođenja uređive napomene imao tvrdo kodiranu atribuciju
	// u predlošku. Sačuvaj je kao podatak koji administrator može mijenjati.
	if justAdded["watercourses.notes"] {
		if _, err := database.Exec(`
			UPDATE watercourses SET notes = ? WHERE code = 'rijeka-dunav' AND notes = ''`,
			"Opisni podaci (duljina, površina sliva, protok, izvor, ušće) potječu iz članka na hrvatskoj Wikipediji: [rijeka Dunav](https://hr.wikipedia.org/wiki/Dunav), suradnici Wikipedije, licenca [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/deed.hr)."); err != nil {
			return fmt.Errorf("greška pri prijenosu napomene Dunava: %w", err)
		}
	}

	// Geometrija vodotoka s polilinijom i stacionažama (rkm) popunjava se
	// iz ugrađenog paketa u bazu ako u bazi još nije upisana, kako bi
	// vrijedila distribuirana sinkronizacija među čvorovima.
	for _, code := range []string{"rijeka-dunav", "rijeka-drava", "rijeka-mura"} {
		if geo, err := geometrija.Ucitaj("", code); err == nil && len(geo) > 0 {
			_, _ = database.Exec(`UPDATE watercourses SET geometry = ? WHERE code = ? AND (geometry = '' OR geometry IS NULL)`, string(geo), code)
		}
	}

	// Zadane koordinate za postaje na Dunavu, Dravi i Muri ako još nisu postavljene.
	for _, st := range []struct {
		code string
		lat  float64
		lon  float64
	}{
		{"ilok", 45.231083, 19.401583},
		{"bezdan", 45.850278, 18.867500},
		{"apatin", 45.670556, 18.966944},
		{"bogojevo", 45.526944, 19.088611},
		{"mohacs", 45.992222, 18.688889},
		{"dunaszekcso", 46.084722, 18.761944},
		{"baja", 46.177222, 18.948333},
		{"paks", 46.626111, 18.866944},
		{"dunafoldvar", 46.808056, 18.932778},
		{"budapest", 47.494722, 19.049444},
		{"esztergom", 47.796111, 18.735000},
		{"komarno", 47.753889, 18.128611},
		{"nagybajcs", 47.765556, 17.697778},
		{"bratislava", 48.140833, 17.110556},
		{"backa-palanka", 45.241667, 19.390000},
		// Drava
		{"barcs", 45.945278, 17.461667},
		{"dravaszabolcs", 45.761111, 18.165000},
		{"szentborbas", 45.863118, 17.650239},
		{"vizvar", 46.085000, 17.224000},
		{"ortilos", 46.311000, 16.883000},
		// Mura
		{"gornja-radgona", 46.675200, 15.992600},
		{"letenye", 46.425940, 16.690180},
	} {
		_, _ = database.Exec(`UPDATE stations SET latitude = ?, longitude = ?, updated_at = CURRENT_TIMESTAMP WHERE code = ? AND (latitude IS NULL OR longitude IS NULL)`, st.lat, st.lon, st.code)
	}

	// Kanali za zapise otprije stupca: očitanje ide u područje svoje letve
	// (postaja preko dionice, objekt izravno) i godinu mjerenja, dnevnik u
	// svoje područje i godinu; knjiga preuzima kanal s površine
	// Kazala na stupcima kanala tek ovdje, kad stupci sigurno postoje i u
	// bazama nastalim prije njih
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_versions_channel ON record_versions(node_id, channel, version_id)`,
		// kanal bez autora: pregled i brisanje kanala na stranici Pretplate
		// (channel = ? AND node_id <> ?) inače prolaze cijelu knjigu, za
		// svaki kanal koji se ne prati
		`CREATE INDEX IF NOT EXISTS idx_versions_po_kanalu ON record_versions(channel, node_id, version_id)`,
		// zid (Naslovna, Događanja): najnovijih 200 verzija zadanih entiteta.
		// Bez kazala po entitetu i verziji SQLite slaže sve verzije očitanja
		// (stotine tisuća) da bi uzeo najnovije; s njim za svaki entitet čita
		// samo vrh i staje kad ima dovoljno
		`CREATE INDEX IF NOT EXISTS idx_versions_entitet_verzija ON record_versions(entity, version_id)`,
		// verzije letve po šifri, pod kojom god oznakom: primjena svake letve
		// pita ima li noviju, a bez kazala čita sve novije verzije svih letava
		`CREATE INDEX IF NOT EXISTS idx_versions_sifra_letve ON record_versions(` + SifraVerzijeLetve + `, version_id) WHERE entity = 'stations'`,
		// obrisani upisi, listovi i dežurstva po dnevniku: primjena svakog
		// ovjerenog dnevnika ih usklađuje s ovjerom, a bez kazala čita sva
		// brisanja te vrste
		`CREATE INDEX IF NOT EXISTS idx_versions_brisanja_dnevnika ON record_versions(entity, ` + DnevnikVerzije + `, entity_id) WHERE archived = 1`,
		`CREATE INDEX IF NOT EXISTS idx_readings_channel ON readings(channel)`,
		// je li vodostaj preuzetog očitanja promijenio čovjek (trag ispravka
		// po očitanju), pita se za svako očitanje koje ulazi u račun ispravka
		`CREATE INDEX IF NOT EXISTS idx_odbacena_ocitanje ON odbacena_ocitanja(ocitanje)`,
		// vodostaji mjernih uređaja, za prepoznavanje kvara: popis letava i
		// naslovna čitaju ih za svaku letvu iznad praga i njezine susjede.
		// Uvjet mora ostati isti kao u upitu (plato, upitOcitanja)
		`CREATE INDEX IF NOT EXISTS idx_readings_uredjaj ON readings(station_id, measured_at, level_cm, source)
			WHERE level_cm IS NOT NULL AND source <> 'RUČNO'`,
		// roba na putu: slanja koja čekaju zaprimanje (Odluke 16. 11. 2026., Na putu)
		`CREATE INDEX IF NOT EXISTS idx_mts_promet_prema ON mts_promet(prema_skladiste_id, prema_area_id) WHERE kolicina < 0`,
	} {
		if _, err := database.Exec(stmt); err != nil {
			return fmt.Errorf("greška pri kazalu kanala: %w", err)
		}
	}
	if justAdded["readings.channel"] || justAdded["journals.channel"] || justAdded["record_versions.channel"] {
		for _, stmt := range []string{
			`UPDATE readings SET channel = 'ocitanja/' || src.area || '/' || strftime('%Y', readings.measured_at) FROM (
				SELECT r.id AS rid, COALESCE(
					(SELECT s.area_id FROM section_stations ss JOIN sections s ON s.code = ss.section_code WHERE ss.station_id = r.station_id LIMIT 1),
					(SELECT st.area_id FROM structures st WHERE st.id = r.structure_id), 0) AS area
				FROM readings r) AS src WHERE readings.id = src.rid AND src.area > 0 AND readings.channel = ''`,
			`UPDATE journals SET channel = 'dnevnici/' || area_id || '/' || CASE WHEN year > 0 THEN year ELSE strftime('%Y', created_at) END
				WHERE area_id > 0 AND channel = ''`,
			`UPDATE record_versions SET channel = (SELECT channel FROM readings WHERE readings.id = record_versions.entity_id)
				WHERE entity = 'readings' AND channel = '' AND potpis = '' AND EXISTS (SELECT 1 FROM readings WHERE readings.id = record_versions.entity_id)`,
			`UPDATE record_versions SET channel = (SELECT channel FROM journals WHERE journals.id = record_versions.entity_id)
				WHERE entity = 'journals' AND channel = '' AND potpis = '' AND EXISTS (SELECT 1 FROM journals WHERE journals.id = record_versions.entity_id)`,
			`UPDATE record_versions SET channel = (SELECT j.channel FROM journal_sheets sh JOIN journals j ON j.id = sh.journal_id WHERE sh.id = record_versions.entity_id)
				WHERE entity = 'journal_sheets' AND channel = '' AND potpis = '' AND EXISTS (SELECT 1 FROM journal_sheets WHERE journal_sheets.id = record_versions.entity_id)`,
			`UPDATE record_versions SET channel = (SELECT j.channel FROM journal_entries e JOIN journals j ON j.id = e.journal_id WHERE e.id = record_versions.entity_id)
				WHERE entity = 'journal_entries' AND channel = '' AND potpis = '' AND EXISTS (SELECT 1 FROM journal_entries WHERE journal_entries.id = record_versions.entity_id)`,
		} {
			if _, err := database.Exec(stmt); err != nil {
				return fmt.Errorf("greška pri dodjeli kanala postojećim zapisima: %w", err)
			}
		}
	}

	for _, fix := range dataFixups {
		if _, err := database.Exec(fix); err != nil {
			return fmt.Errorf("greška pri usklađivanju podataka (%s): %w", fix, err)
		}
	}

	// Dnevnik se veže na centar, a to traži da area_id prestane biti obvezan —
	// jedino što se u SQLiteu ne da s ALTER, nego ponovnom izradom tablice.
	if err := preslozidnevnike(database); err != nil {
		return err
	}

	return rekeySeedIdentities(database)
}

type prekodiranaVeza struct{ old, new string }

// letveZaPrekodiranjeIzBaze čita postaje čija oznaka nije stalna oznaka iz šifre.
func letveZaPrekodiranjeIzBaze(database *sql.DB) ([]letvaZaPrekodiranje, error) {
	var stations []letvaZaPrekodiranje
	rows, err := database.Query(`SELECT id, code FROM stations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		if want := StableID("station", code).String(); want != id {
			stations = append(stations, letvaZaPrekodiranje{id, want, code})
		}
	}
	return stations, rows.Err()
}

// vezeZaPrekodiranje čita veze postaja i dionica čija oznaka nije stalna oznaka iz para.
func vezeZaPrekodiranje(tx *sql.Tx) ([]prekodiranaVeza, error) {
	linkRows, err := tx.Query(`SELECT id, section_code, station_id FROM section_stations`)
	if err != nil {
		return nil, err
	}
	defer linkRows.Close()
	var links []prekodiranaVeza
	for linkRows.Next() {
		var id, code, station string
		if err := linkRows.Scan(&id, &code, &station); err != nil {
			return nil, err
		}
		if want := StableID("section_station", code+"|"+station).String(); want != id {
			links = append(links, prekodiranaVeza{id, want})
		}
	}
	return links, linkRows.Err()
}

// rekeySeedIdentities prevodi postaje seedane starim, nasumičnim UUID-ovima
// na determinističke — bez toga bi dva čvora imala istu postaju pod dva
// identiteta i sinkronizacija bi pukla. Prekodiraju se i sve reference:
// veze s dionicama, očitanja, poddionice i knjiga verzija (i sadržaj
// verzija, koji identifikator nosi kao tekst). Potpisane verzije ostaju pod
// oznakom pod kojom su nastale; na postaju pod novom oznakom preslikava ih
// primjena (repository, letvaNaPovrsini). Postaja otvorena u programu odmah
// dobiva determinističku oznaku (OznakaNoveLetve), pa se prekodira samo
// postaja iz starijeg programa i postaja kojoj je promijenjena šifra. Na
// kraju se na letvu vrati i ono što pokazuje na oznaku pod kojom letve više
// nema, a u knjizi je pod njom letva iste šifre (prebaciNaLetveIsteSifre).
//
// Korisnici i zaduženja se više ne prekodiraju. Korisnik dobije stalni
// identifikator već pri stvaranju, a zaduženje je nova činjenica i nosi
// svoj. Prepisivanje sinkroniziranih verzija na mjestu davalo je istom
// version_id različit sadržaj na različitim čvorovima, a brojanje
// zaduženja po redoslijedu redaka srušilo je kućni server (2.10.2026.).
// Preimenovani korisnik zadržava svoj identifikator.
func rekeySeedIdentities(database *sql.DB) error {
	// postaje: identitet iz šifre
	stations, err := letveZaPrekodiranjeIzBaze(database)
	if err != nil {
		return err
	}

	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Roditelj i djeca mijenjaju identifikator u istoj transakciji; provjera
	// stranih ključeva se odgađa do commita, kad je sve opet dosljedno
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}

	prekodirano := 0
	for _, r := range stations {
		da, err := prekodirajLetvu(tx, r)
		if err != nil {
			return err
		}
		if da {
			prekodirano++
		}
	}
	vraceno, err := prebaciNaLetveIsteSifre(tx)
	if err != nil {
		return err
	}
	// veze postaja i dionica: i njihov id slijedi iz para
	links, err := vezeZaPrekodiranje(tx)
	if err != nil {
		return err
	}
	for _, r := range links {
		if _, err := tx.Exec(`UPDATE section_stations SET id = ? WHERE id = ?`, r.new, r.old); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	if prekodirano+len(links) > 0 {
		fmt.Printf("Identiteti prekodirani na determinističke: %d postaja, %d veza\n",
			prekodirano, len(links))
	}
	if vraceno > 0 {
		fmt.Printf("Na letvu iste šifre vraćeno %d zapisa koji su pokazivali na oznaku bez letve\n", vraceno)
	}
	return nil
}

// letvaZaPrekodiranje je letva čija oznaka nije stalna oznaka iz šifre
type letvaZaPrekodiranje struct{ old, new, sifra string }

// prekodirajLetvu prebaci letvu i sve što na nju pokazuje na stalnu oznaku.
// Oznaku koju drži druga letva (šifra joj je promijenjena, a ovo je prvo
// pokretanje nakon toga) ili pod kojom je u knjizi povijest letve s drugom
// šifrom letva ne preuzima: upis bi pao na istoj oznaci i program se ne bi
// digao, a povijest dviju letava bi se pomiješala. Tada vraća false, a letva
// se prekodira kad oznaka bude slobodna.
func prekodirajLetvu(tx *sql.Tx, r letvaZaPrekodiranje) (bool, error) {
	zauzeta, err := oznakaZapisaZauzeta(context.Background(), tx, "stations", upitPostojiLetva, r.new, r.sifra)
	if err != nil || zauzeta {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE stations SET id = ? WHERE id = ?`, r.new, r.old); err != nil {
		return false, fmt.Errorf("prekodiranje postaje %s → %s: %w", r.old, r.new, err)
	}
	if _, err := prebaciNaLetvu(tx, r.old, r.new); err != nil {
		return false, err
	}
	return true, zamijeniUKnjizi(tx, r.old, r.new)
}

// prebaciNaLetvu prebaci sve što na površini pokazuje na staru oznaku letve
// na novu i vrati koliko je zapisa promijenjeno. Letvu samu i knjigu ne dira.
// Upiti stoje u tijelu funkcije, da ih vidi straža knjige
// (TestEpizodeObraneSeMijenjajuSamoKrozKnjigu).
func prebaciNaLetvu(tx *sql.Tx, old, new string) (int64, error) {
	// Sve što pokazuje na letvu mora poći za njom. Očitanja, građevine,
	// epizode obrane i akti ostali su jednom iza, i letva se digla prazna dok
	// joj je sedamnaest godina niza visjelo o identitetu kojeg više nema. Novu
	// tablicu sa station_id dopisati i ovdje. Veza s dionicom i zaboravljeno
	// razdoblje koje letva pod novom oznakom već ima ostaju pod starom:
	// premještanje bi palo na jedinstvenom ključu i program se ne bi digao.
	referenceLetve := []string{
		`UPDATE OR IGNORE section_stations SET station_id = ? WHERE station_id = ?`,
		`UPDATE readings SET station_id = ? WHERE station_id = ?`,
		`UPDATE structures SET station_id = ? WHERE station_id = ?`,
		`UPDATE structures SET station_down_id = ? WHERE station_down_id = ?`,
		`UPDATE defense_episodes SET station_id = ? WHERE station_id = ?`,
		`UPDATE akti SET station_id = ? WHERE station_id = ?`,
		`UPDATE OR IGNORE zaboravljena_javna SET station_id = ? WHERE station_id = ?`,
	}
	// Vodotok nosi dodatne mjerodavne letve, a poddionica mjerodavne postaje u
	// svom zapisu. Bez ovoga poddionica ostaje pokazivati na identitet kojeg
	// više nema, pa povezivanje poddionica na registre pri sljedećem
	// pokretanju pukne na stranom ključu i program se ne digne.
	referenceLetveUZapisu := []string{
		`UPDATE watercourses SET extra_station_ids = REPLACE(extra_station_ids, ?, ?) WHERE extra_station_ids LIKE '%' || ? || '%'`,
		`UPDATE sections SET parts = REPLACE(parts, ?, ?) WHERE parts LIKE '%' || ? || '%'`,
	}
	var ukupno int64
	izvrsi := func(upit string, args ...any) error {
		res, err := tx.Exec(upit, args...)
		if err != nil {
			return fmt.Errorf("prekodiranje postaje %s → %s (%s): %w", old, new, upit, err)
		}
		n, err := res.RowsAffected()
		ukupno += n
		return err
	}
	for _, upit := range referenceLetve {
		if err := izvrsi(upit, new, old); err != nil {
			return ukupno, err
		}
	}
	for _, upit := range referenceLetveUZapisu {
		if err := izvrsi(upit, old, new, old); err != nil {
			return ukupno, err
		}
	}
	return ukupno, nil
}

// zamijeniUKnjizi zamijeni oznaku u nepotpisanim verzijama knjige, koja
// identifikator nosi i u ključu i u sadržaju
func zamijeniUKnjizi(tx *sql.Tx, old, new string) error {
	_, err := tx.Exec(`UPDATE record_versions SET entity_id = REPLACE(entity_id, ?, ?), payload = REPLACE(payload, ?, ?)
		WHERE potpis = '' AND (entity_id LIKE '%' || ? || '%' OR payload LIKE '%' || ? || '%')`, old, new, old, new, old, old)
	if err != nil {
		return fmt.Errorf("prekodiranje %s → %s u knjizi: %w", old, new, err)
	}
	return nil
}

// prebaciNaLetveIsteSifre vraća na letvu ono što pokazuje na oznaku koje na
// površini nema, a pod kojom je u knjizi letva iste šifre (pravilo kao pri
// primjeni, LetvaPoPovijestiSifara). Tako ostane kad se brisanje letve i
// njezina novija izmjena križaju pod različitim oznakama: računalo koje je
// letvu obrisalo dobije je natrag pod stalnom oznakom, a njegova očitanja
// ostanu pod starom. Knjiga ostaje kakva je; primjena verzije pod starom
// oznakom ionako ide na letvu. Vraća koliko je zapisa promijenjeno.
func prebaciNaLetveIsteSifre(tx *sql.Tx) (int64, error) {
	ctx := context.Background()
	stare, err := oznakeBezLetve(ctx, tx)
	if err != nil {
		return 0, err
	}
	var ukupno int64
	for _, stara := range stare {
		letva, err := LetvaPoPovijestiSifara(ctx, tx, stara)
		if err != nil {
			return ukupno, err
		}
		if letva == "" {
			continue
		}
		n, err := prebaciNaLetvu(tx, stara, letva)
		ukupno += n
		if err != nil {
			return ukupno, err
		}
	}
	return ukupno, nil
}

// oznakeBezLetve su oznake letava iz knjige pod kojima na površini nema letve
func oznakeBezLetve(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT entity_id FROM record_versions
		WHERE entity = 'stations' AND entity_id NOT IN (SELECT id FROM stations)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var oznake []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		oznake = append(oznake, o)
	}
	return oznake, rows.Err()
}

// bezPotpisanih je uvjet kojim izmjena knjige na mjestu preskače potpisane
// verzije
const bezPotpisanih = " AND potpis = ''"

// upitiKnjige prilagodi izmjenu knjige na mjestu bazi: knjiga bez stupca
// potpis nema ni potpisanih verzija, pa joj se uvjet bezPotpisanih skida.
// Kad se stupac ne da provjeriti, uvjet ostaje i upit javi grešku sam.
func upitiKnjige(database *sql.DB) func(string) string {
	if ima, err := columnExists(database, "record_versions", "potpis"); err != nil || ima {
		return func(q string) string { return q }
	}
	return func(q string) string { return strings.ReplaceAll(q, bezPotpisanih, "") }
}

func columnExists(database *sql.DB, table, column string) (bool, error) {
	var count int
	err := database.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("greška pri provjeri stupca %s.%s: %w", table, column, err)
	}
	return count > 0, nil
}

// preslozidnevnike vezuje dnevnik na CENTAR umjesto na branjeno područje.
//
// Dnevnik COP-a je bilježnica jednog centra, ne jednog područja. Dežurni u
// Osijeku vodi jednu bilježnicu bez obzira gdje je obrana proglašena — dežura
// zbog Virovitice, ali piše u dnevnik COP-a Osijek. Ako i Virovitica ima
// dežurnog, njegov upis ide u isti taj dnevnik, samo pod njegovim imenom.
//
// Zato area_id prestaje biti obvezan: sektorski COP pokriva pet područja i
// nijedno od njih nije "njegovo". Dnevnici usluga A.02 i A.03 i dalje su po
// području i ondje area_id ostaje popunjen.
//
// SQLite ne zna maknuti NOT NULL s ALTER, pa se tablica radi iznova i redci se
// prepišu. Danas ih je nula, ali postupak mora biti isti — sutra neće biti.
func preslozidnevnike(database *sql.DB) error {
	obvezan, err := stupacJeObvezan(database, "journals", "area_id")
	if err != nil || !obvezan {
		return err
	}

	// Redoslijed je onaj iz upute SQLitea, i nije proizvoljan.
	//
	// Nova tablica nastaje pod PRIVREMENIM imenom i preimenuje se na kraju.
	// Obrnuto — preimenovati staru pa je obrisati — ne radi: SQLite pri
	// preimenovanju prepiše strane ključeve djece da pokazuju na novo ime, pa
	// ih DROP kaskadom odnese sa sobom. Prva izvedba je tako obrisala sve
	// zapise dnevnika, a test je to uhvatio.
	//
	// Strani ključevi se gase oko cijelog zahvata, jer pragma ne djeluje unutar
	// transakcije. Provjera cjelovitosti prije potvrde hvata ono što bi gašenje
	// propustilo.
	if _, err := database.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer database.Exec(`PRAGMA foreign_keys = ON`)

	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, q := range []string{
		`CREATE TABLE journals_novo (
			id TEXT PRIMARY KEY,
			area_id INTEGER REFERENCES areas(id),
			-- Prazno, ne '': stupac ima strani ključ, a prazan niz ne postoji u
			-- tablici sektora, pa bi svaki dnevnik bez centra pao na vezi.
			-- Dnevnici usluga A.02 i A.03 nemaju centar nego područje.
			centar_sektor TEXT REFERENCES sectors(id),
			centar_podrucje INTEGER REFERENCES areas(id),
			kind TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			year INTEGER NOT NULL DEFAULT 0,
			contract TEXT NOT NULL DEFAULT '',
			reconstruction INTEGER NOT NULL DEFAULT 0,
			section_code TEXT NOT NULL DEFAULT '',
			structure_id TEXT NOT NULL DEFAULT '',
			contractor TEXT NOT NULL DEFAULT '',
			contractor_lead TEXT NOT NULL DEFAULT '',
			contractor_lead_act TEXT NOT NULL DEFAULT '',
			supervisor TEXT NOT NULL DEFAULT '',
			supervisor_act TEXT NOT NULL DEFAULT '',
			supervisor_deputy TEXT NOT NULL DEFAULT '',
			chief_supervisor TEXT NOT NULL DEFAULT '',
			investor TEXT NOT NULL DEFAULT '',
			started_at DATETIME,
			ended_at DATETIME,
			latitude REAL,
			longitude REAL,
			gauges TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			channel TEXT NOT NULL DEFAULT '',
			dezurni_id TEXT NOT NULL DEFAULT '',
			dezurni_ime TEXT NOT NULL DEFAULT '',
			dezurni_od DATETIME,
			zakljucio_id TEXT NOT NULL DEFAULT '',
			zakljucio TEXT NOT NULL DEFAULT '',
			zakljuceno_at DATETIME,
			ovjereni_zapisi TEXT NOT NULL DEFAULT ''
		)`,
		`INSERT INTO journals_novo (id, area_id, kind, title, year, contract, reconstruction,
			section_code, structure_id, contractor, contractor_lead, contractor_lead_act,
			supervisor, supervisor_act, supervisor_deputy, chief_supervisor, investor,
			started_at, ended_at, latitude, longitude, gauges, notes, created_by,
			created_at, updated_at, channel, zakljucio_id, zakljucio, zakljuceno_at, ovjereni_zapisi)
		 SELECT id, area_id, kind, title, year, contract, reconstruction,
			section_code, structure_id, contractor, contractor_lead, contractor_lead_act,
			supervisor, supervisor_act, supervisor_deputy, chief_supervisor, investor,
			started_at, ended_at, latitude, longitude, gauges, notes, created_by,
			created_at, updated_at, channel, zakljucio_id, zakljucio, zakljuceno_at, ovjereni_zapisi
		 FROM journals`,
		`DROP TABLE journals`,
		`ALTER TABLE journals_novo RENAME TO journals`,
		`CREATE INDEX IF NOT EXISTS idx_journals_area ON journals(area_id)`,
		`CREATE INDEX IF NOT EXISTS idx_journals_centar ON journals(centar_sektor, centar_podrucje)`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("preslagivanje dnevnika (%.40s…): %w", q, err)
		}
	}

	// Ako je zamjena ostavila dijete bez roditelja, bolje je ne potvrditi.
	var pokvarenih int
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&pokvarenih); err != nil {
		return err
	}
	if pokvarenih > 0 {
		return fmt.Errorf("preslagivanje dnevnika ostavilo %d pokvarenih veza — ništa nije promijenjeno",
			pokvarenih)
	}
	return tx.Commit()
}

// stupacJeObvezan javlja nosi li stupac NOT NULL.
func stupacJeObvezan(database *sql.DB, tablica, stupac string) (bool, error) {
	var notnull int
	err := database.QueryRow(
		`SELECT "notnull" FROM pragma_table_info(?) WHERE name = ?`, tablica, stupac).Scan(&notnull)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return notnull == 1, nil
}
