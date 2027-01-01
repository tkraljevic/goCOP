CREATE TABLE sectors (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			vgo_name TEXT NOT NULL,
			center_cop TEXT NOT NULL,
			address TEXT,
			phone TEXT,
			email TEXT,
			level INTEGER NOT NULL DEFAULT 2
		, vgo_phone TEXT NOT NULL DEFAULT '');

CREATE TABLE areas (
			id INTEGER PRIMARY KEY,
			sector_id TEXT NOT NULL REFERENCES sectors(id),
			name TEXT NOT NULL,
			vgi_name TEXT NOT NULL,
			subcenter TEXT,
			contractor_name TEXT,
			direct_to_sector INTEGER NOT NULL DEFAULT 0
		, vgi_phone TEXT NOT NULL DEFAULT '', vgi_address TEXT NOT NULL DEFAULT '', subcenter_address TEXT NOT NULL DEFAULT '', subcenter_phone TEXT NOT NULL DEFAULT '', subcenter_email TEXT NOT NULL DEFAULT '', latitude REAL NOT NULL DEFAULT 0, longitude REAL NOT NULL DEFAULT 0);

CREATE TABLE contractors (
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
		);

CREATE TABLE contractor_assignments (
			id TEXT PRIMARY KEY,
			contractor_id TEXT NOT NULL,
			sector_id TEXT NOT NULL,
			area_id INTEGER NOT NULL DEFAULT 0,
			note TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE INDEX idx_contractor_assignments_contractor ON contractor_assignments(contractor_id);

CREATE TABLE dezurstva (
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
		);

CREATE INDEX idx_dezurstva_journal ON dezurstva(journal_id, od);

CREATE TABLE blagdani (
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
		);

CREATE TABLE dnevna_izvjesca (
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
		, trag_predaje TEXT NOT NULL DEFAULT '');

CREATE UNIQUE INDEX idx_dnevna_izvjesca_dan ON dnevna_izvjesca(section_code, dan);

CREATE INDEX idx_dnevna_izvjesca_journal ON dnevna_izvjesca(journal_id, dan);

CREATE TABLE sektorska_izvjesca (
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
		, trag_predaje TEXT NOT NULL DEFAULT '');

CREATE UNIQUE INDEX idx_sektorska_izvjesca_dan ON sektorska_izvjesca(sektor, dan);

CREATE TABLE mts_vrste (
			id TEXT PRIMARY KEY,
			grupa TEXT NOT NULL,
			redoslijed INTEGER NOT NULL DEFAULT 0,
			naziv TEXT NOT NULL,
			jedinica TEXT NOT NULL DEFAULT 'kom',
			oblici TEXT NOT NULL DEFAULT '[]',
			aktivna INTEGER NOT NULL DEFAULT 1,
			napomena TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE mts_skladista (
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
		);

CREATE INDEX idx_mts_skladista_sektor ON mts_skladista(sektor, area_id);

CREATE TABLE mts_promet (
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
		);

CREATE INDEX idx_mts_promet_skladiste ON mts_promet(skladiste_id, vrsta_id, oblik);

CREATE INDEX idx_mts_promet_teren ON mts_promet(journal_id, area_id, section_code, vrsta_id);

CREATE INDEX idx_mts_promet_datum ON mts_promet(datum);

CREATE INDEX idx_mts_promet_veza ON mts_promet(veza_id);

CREATE TABLE mts_popisi (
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
		);

CREATE UNIQUE INDEX idx_mts_popisi_dan ON mts_popisi(skladiste_id, dan);

CREATE TABLE mts_potrebe (
			id TEXT PRIMARY KEY,
			skladiste_id TEXT NOT NULL,
			godina INTEGER NOT NULL,
			vrsta_id TEXT NOT NULL,
			kolicina REAL NOT NULL DEFAULT 0,
			napomena TEXT NOT NULL DEFAULT '',
			user_name TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE akti (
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
		, storno TEXT NOT NULL DEFAULT '', potvrde TEXT NOT NULL DEFAULT '', upozorenja_primatelja TEXT NOT NULL DEFAULT '', zamjene_skena TEXT NOT NULL DEFAULT '', led INTEGER NOT NULL DEFAULT 0, vodostaj_napomena TEXT NOT NULL DEFAULT '');

CREATE INDEX idx_akti_sektor_vrijedi ON akti(sektor, vrijedi DESC);

CREATE TABLE akti_rjesenja_oznaka (
			id TEXT PRIMARY KEY,
			sektor TEXT NOT NULL,
			oznaka TEXT NOT NULL DEFAULT '',
			akti TEXT NOT NULL DEFAULT '[]',
			napomena TEXT NOT NULL DEFAULT '',
			rijesio_id TEXT NOT NULL DEFAULT '',
			rijesio TEXT NOT NULL DEFAULT '',
			kad DATETIME NOT NULL
		, kodovi TEXT NOT NULL DEFAULT '');

CREATE TABLE akti_brojac (
			sektor TEXT NOT NULL,
			godina INTEGER NOT NULL,
			zadnji INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (sektor, godina)
		);

CREATE TABLE sluzbe (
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
		);

CREATE INDEX idx_sluzbe_county ON sluzbe(county_id);

CREATE TABLE propisi (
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
		);

CREATE INDEX idx_propisi_adresa ON propisi(adresa);

CREATE TABLE propisi_izmjene (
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
		);

CREATE INDEX idx_propisi_izmjene_propis ON propisi_izmjene(propis_id);

CREATE TABLE propisi_dijelovi (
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
		);

CREATE INDEX idx_propisi_dijelovi_propis ON propisi_dijelovi(propis_id, izmjena_id, redni);

CREATE TABLE propisi_potvrde (
			id TEXT PRIMARY KEY,
			propis_id TEXT NOT NULL REFERENCES propisi(id) ON DELETE CASCADE,
			izmjena_id TEXT NOT NULL REFERENCES propisi_izmjene(id) ON DELETE CASCADE,
			oznaka TEXT NOT NULL,
			sadrzaj TEXT NOT NULL,
			potvrdjeno DATETIME NOT NULL,
			created_at DATETIME NOT NULL
		);

CREATE INDEX idx_propisi_potvrde_propis ON propisi_potvrde(propis_id);

CREATE INDEX idx_propisi_potvrde_izmjena ON propisi_potvrde(izmjena_id, oznaka);

CREATE TABLE cuvani_dani (
			dan TEXT PRIMARY KEY,
			razlog TEXT NOT NULL,
			oznacio TEXT NOT NULL DEFAULT '',
			oznacio_id TEXT NOT NULL DEFAULT '',
			oznaceno DATETIME NOT NULL
		);

CREATE TABLE kvarovi_uredjaja (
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
		);

CREATE INDEX idx_kvarovi_uredjaja_letva ON kvarovi_uredjaja(letva, od);

CREATE TABLE zaboravljena_javna (
			station_id TEXT NOT NULL,
			origin TEXT NOT NULL,
			od DATETIME NOT NULL,
			do_ DATETIME NOT NULL,
			PRIMARY KEY (station_id, origin, od)
		) WITHOUT ROWID;

CREATE TABLE preuzimanja_letve (
			letva TEXT NOT NULL,
			kad DATETIME NOT NULL,
			zadnje DATETIME,
			PRIMARY KEY (letva, kad)
		) WITHOUT ROWID;

CREATE TABLE dan_posla (
			posao TEXT PRIMARY KEY,
			dan TEXT NOT NULL,
			kad DATETIME NOT NULL
		) WITHOUT ROWID;

CREATE TABLE prijave_gresaka (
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
		);

CREATE INDEX idx_prijave_gresaka_korisnik ON prijave_gresaka(user_id, id);

CREATE INDEX idx_prijave_gresaka_stanje ON prijave_gresaka(stanje, id);

CREATE TABLE prijave_gresaka_odgovori (
			id TEXT PRIMARY KEY,
			prijava_id TEXT NOT NULL,
			tekst TEXT NOT NULL,
			odgovorio TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);

CREATE INDEX idx_prijave_gresaka_odgovori ON prijave_gresaka_odgovori(prijava_id, id);

CREATE TABLE prijave_gresaka_posta (
			prijava_id TEXT PRIMARY KEY,
			poslano_at DATETIME NOT NULL
		);

CREATE INDEX idx_prijave_gresaka_posta_vrijeme ON prijave_gresaka_posta(poslano_at);

CREATE TABLE akti_izvornici (
			akt_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);

CREATE TABLE akti_slanja (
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
		);

CREATE INDEX idx_akti_slanja_akt ON akti_slanja(akt_id);

CREATE TABLE posta_racuni (
			user_id TEXT PRIMARY KEY,
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			otisak_lozinke BLOB,
			updated_at DATETIME NOT NULL
		, posluzitelj TEXT NOT NULL DEFAULT '');

CREATE TABLE hidroview_racuni (
			letva TEXT PRIMARY KEY,
			adresa TEXT NOT NULL DEFAULT '',
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE racuni_sustava (
			sustav TEXT PRIMARY KEY,
			korisnik TEXT NOT NULL,
			lozinka BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		, adresa TEXT NOT NULL DEFAULT '', neispravan_od DATETIME, posluzitelj TEXT NOT NULL DEFAULT '');

CREATE TABLE prijave_na_cekanju (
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
		);

CREATE INDEX idx_prijave_na_cekanju_user ON prijave_na_cekanju(user_id);

CREATE TABLE zapamcena_racunala (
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
		);

CREATE INDEX idx_zapamcena_racunala_user ON zapamcena_racunala(user_id);

CREATE TABLE kodovi_prijave (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			vrsta TEXT NOT NULL,
			oznaka TEXT NOT NULL,
			kod_hash BLOB NOT NULL,
			izdao TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			expires_at DATETIME,
			used_at DATETIME
		);

CREATE INDEX idx_kodovi_prijave_user ON kodovi_prijave(user_id, oznaka);

CREATE TABLE postavke (
			id TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE posta_potpisi (
			user_id TEXT PRIMARY KEY,
			html TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE zigovi (
			sektor TEXT PRIMARY KEY,
			mime TEXT NOT NULL,
			slika BLOB NOT NULL,
			uredio TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE potpisi_slike (
			user_id TEXT PRIMARY KEY,
			mime TEXT NOT NULL,
			slika BLOB NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE potpisni_kljucevi (
			user_id TEXT PRIMARY KEY,
			ime TEXT NOT NULL DEFAULT '',
			cert BLOB NOT NULL,
			kljuc BLOB NOT NULL,
			sol BLOB NOT NULL,
			izdao TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE potpisni_izdavatelji (
			cvor TEXT PRIMARY KEY,
			cert BLOB NOT NULL,
			created_at DATETIME NOT NULL
		);

CREATE TABLE vodocuvarski_izvornici (
			list_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE prijave (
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
		);

CREATE INDEX idx_prijave_sektor ON prijave(sektor, area_id, datum);

CREATE TABLE prijave_izvornici (
			prijava_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE vodocuvarski_listovi (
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
		, rekonstrukcija INTEGER NOT NULL DEFAULT 0, izvor TEXT NOT NULL DEFAULT '', prilozi TEXT NOT NULL DEFAULT '[]', napisano_at DATETIME);

CREATE INDEX idx_vodocuvarski_user ON vodocuvarski_listovi(user_id, datum);

CREATE INDEX idx_vodocuvarski_area ON vodocuvarski_listovi(sektor, area_id, datum);

CREATE TABLE vodocuvarski_zadaci (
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
		, izvor TEXT NOT NULL DEFAULT '', obilazak TEXT NOT NULL DEFAULT '');

CREATE INDEX idx_vodocuvarski_zadaci ON vodocuvarski_zadaci(user_id, status, zadano_at);

CREATE TABLE akti_sprance (
			sektor TEXT PRIMARY KEY,
			podaci TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE primatelji (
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
		);

CREATE INDEX idx_mts_potrebe_skladiste ON mts_potrebe(skladiste_id, godina);

CREATE TABLE obracun_postavke (
			id TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE koeficijenti (
			id TEXT PRIMARY KEY,
			mjesto TEXT NOT NULL,
			razred TEXT NOT NULL,
			k REAL NOT NULL,
			updated_at DATETIME NOT NULL
		);

CREATE TABLE users (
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
		);

CREATE TABLE pocetne_lozinke_cekaju (
			user_id TEXT PRIMARY KEY,
			password_hash TEXT NOT NULL,
			napunjeno DATETIME
		);

CREATE TABLE punjenje_za_knjigu (
			entity TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			PRIMARY KEY (entity, entity_id)
		);

CREATE TABLE duties (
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
		, rok DATETIME, istece_s_obranom INTEGER NOT NULL DEFAULT 0, ovisi_o TEXT NOT NULL DEFAULT '');

CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			viewing_as TEXT REFERENCES users(id) ON DELETE SET NULL,
			ip_address TEXT,
			user_agent TEXT,
			expires_at DATETIME NOT NULL,
			created_at DATETIME NOT NULL
		, lozinka_otisak TEXT NOT NULL DEFAULT '');

CREATE TABLE sync_log (
			id TEXT PRIMARY KEY,
			node_id TEXT NOT NULL,
			table_name TEXT NOT NULL,
			record_id TEXT NOT NULL,
			action TEXT NOT NULL,
			data_json TEXT NOT NULL,
			created_at DATETIME NOT NULL
		);

CREATE TABLE sections (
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
		, parts TEXT NOT NULL DEFAULT '[]');

CREATE TABLE counties (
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
		);

CREATE TABLE municipalities (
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
		);

CREATE TABLE settlements (
			id INTEGER PRIMARY KEY,
			municipality_id INTEGER NOT NULL REFERENCES municipalities(id),
			county_id INTEGER NOT NULL REFERENCES counties(id),
			name TEXT NOT NULL,
			postal_code TEXT,
			population INTEGER
		);

CREATE TABLE section_territories (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			county_id INTEGER NOT NULL REFERENCES counties(id),
			municipality_id INTEGER NOT NULL REFERENCES municipalities(id),
			settlement_id INTEGER REFERENCES settlements(id),
			created_at DATETIME NOT NULL
		);

CREATE TABLE stations (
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
		, watercourse_code TEXT NOT NULL DEFAULT '', ograde_niza TEXT NOT NULL DEFAULT '[]', akumulacija_retencija INTEGER NOT NULL DEFAULT 0);

CREATE TABLE watercourses (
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
		, extra_station_ids TEXT NOT NULL DEFAULT '', red TEXT NOT NULL DEFAULT '');

CREATE TABLE kisomjeri (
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
		);

CREATE TABLE slivovi (
			oznaka TEXT PRIMARY KEY,
			naziv TEXT NOT NULL,
			km2 REAL,
			geometry TEXT NOT NULL DEFAULT '',
			napomena TEXT NOT NULL DEFAULT ''
		);

CREATE TABLE section_stations (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			station_id TEXT NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL,
			UNIQUE(section_code, station_id)
		);

CREATE TABLE org_terms (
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
		);

CREATE TABLE subscriptions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL DEFAULT '',
			sector_id TEXT NOT NULL DEFAULT '',
			area_id INTEGER NOT NULL DEFAULT 0,
			year_from INTEGER NOT NULL DEFAULT 0,
			year_to INTEGER NOT NULL DEFAULT 0,
			razina TEXT NOT NULL DEFAULT 'sve',
			drzi_dana INTEGER NOT NULL DEFAULT 0
		);

CREATE TABLE uloge_cvora (
			kljuc TEXT PRIMARY KEY,
			vrijednost TEXT NOT NULL
		);

CREATE TABLE peer_sync (
			node_id TEXT PRIMARY KEY,
			their_frontier TEXT NOT NULL DEFAULT '{}',
			last_attempt DATETIME,
			last_ok DATETIME,
			last_error TEXT NOT NULL DEFAULT '',
			applied INTEGER NOT NULL DEFAULT 0,
			sent INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			fails INTEGER NOT NULL DEFAULT 0
		, program TEXT NOT NULL DEFAULT '', gradnja TEXT NOT NULL DEFAULT '', program_poznat INTEGER NOT NULL DEFAULT 0, tailscale TEXT NOT NULL DEFAULT '', mogucnosti TEXT NOT NULL DEFAULT '', vrste TEXT NOT NULL DEFAULT '', ceka_nadogradnju INTEGER NOT NULL DEFAULT 0, mogucnosti_poznate INTEGER NOT NULL DEFAULT 0, uloge TEXT NOT NULL DEFAULT '', karta TEXT NOT NULL DEFAULT '', adrese TEXT NOT NULL DEFAULT '', put TEXT NOT NULL DEFAULT '', put_privatna INTEGER NOT NULL DEFAULT 0, rtt_ms INTEGER NOT NULL DEFAULT 0, put_od DATETIME, put_razlog TEXT NOT NULL DEFAULT '', put_pokusaji INTEGER NOT NULL DEFAULT 0, put_uspjesi INTEGER NOT NULL DEFAULT 0, put_neuspjesi INTEGER NOT NULL DEFAULT 0, put_primljeno INTEGER NOT NULL DEFAULT 0, put_poslano INTEGER NOT NULL DEFAULT 0, zadnji_zvao TEXT NOT NULL DEFAULT '', priprema_pokusaji INTEGER NOT NULL DEFAULT 0, priprema_uspjesi INTEGER NOT NULL DEFAULT 0, priprema_neuspjesi INTEGER NOT NULL DEFAULT 0);

CREATE TABLE rupe_knjige (
			node_id TEXT NOT NULL,
			channel TEXT NOT NULL,
			odbijeno_od TEXT NOT NULL DEFAULT '',
			odbijeno_do TEXT NOT NULL DEFAULT '',
			trazi_od TEXT NOT NULL DEFAULT '',
			trazi_do TEXT NOT NULL DEFAULT '',
			trazi_nastalo DATETIME,
			PRIMARY KEY (node_id, channel)
		);

CREATE TABLE rupe_pravilo (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			mjeseci INTEGER NOT NULL,
			pracene TEXT NOT NULL DEFAULT '[]',
			rub TEXT NOT NULL DEFAULT '',
			zapisano DATETIME NOT NULL
		);

CREATE TABLE razmjena_odbijeno (
			dan TEXT NOT NULL,
			vrsta TEXT NOT NULL,
			put TEXT NOT NULL DEFAULT '',
			razlog TEXT NOT NULL,
			racunalo TEXT NOT NULL DEFAULT '',
			broj INTEGER NOT NULL,
			zadnje DATETIME NOT NULL,
			PRIMARY KEY (dan, vrsta, put, razlog, racunalo)
		);

CREATE TABLE pomocnik_pozivi (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			vrijeme DATETIME NOT NULL,
			korisnik_id TEXT NOT NULL DEFAULT '',
			alat TEXT NOT NULL,
			ulaz TEXT NOT NULL DEFAULT '',
			trajanje_ms INTEGER NOT NULL DEFAULT 0,
			ishod TEXT NOT NULL,
			greska TEXT NOT NULL DEFAULT '',
			izvor TEXT NOT NULL DEFAULT ''
		);

CREATE INDEX idx_pomocnik_pozivi_korisnik ON pomocnik_pozivi(korisnik_id, vrijeme);

CREATE TABLE pomocnik_kljucevi (
			id TEXT PRIMARY KEY,
			korisnik_id TEXT NOT NULL,
			ime TEXT NOT NULL,
			sazetak TEXT NOT NULL UNIQUE,
			izraden DATETIME NOT NULL,
			zadnja_upotreba DATETIME,
			opozvan DATETIME
		, upis INTEGER NOT NULL DEFAULT 0);

CREATE INDEX idx_pomocnik_kljucevi_korisnik ON pomocnik_kljucevi(korisnik_id, izraden);

CREATE TABLE prava_na_potvrdi (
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
		);

CREATE INDEX idx_prava_na_potvrdi_zapis ON prava_na_potvrdi(entity, entity_id, version_id);

CREATE TABLE prava_vlastite (
			version_id TEXT PRIMARY KEY
		);

CREATE TABLE stara_lozinka_ishod (
			otisak TEXT PRIMARY KEY,
			inacica TEXT NOT NULL,
			otvara INTEGER NOT NULL
		);

CREATE TABLE obnova_obradjena (
			node_id TEXT PRIMARY KEY,
			potpis TEXT NOT NULL,
			kad DATETIME NOT NULL
		);

CREATE TABLE peers (
			node_id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			public_key TEXT NOT NULL,
			addresses TEXT NOT NULL DEFAULT '[]',
			is_bootstrap INTEGER NOT NULL DEFAULT 0,
			last_seen DATETIME,
			last_sync DATETIME,
			last_sync_note TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);

CREATE TABLE network (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			name TEXT NOT NULL,
			public_key TEXT NOT NULL,
			joined_at DATETIME NOT NULL
		, protokol TEXT NOT NULL DEFAULT 'gocop', kopija_kljuca DATETIME);

CREATE TABLE memberships (
			node_id TEXT PRIMARY KEY,
			public_key TEXT NOT NULL,
			network TEXT NOT NULL,
			issued_by TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			expires_at DATETIME NOT NULL,
			signature TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			primatelj TEXT NOT NULL DEFAULT ''
		);

CREATE TABLE ovlasti (
			node_id TEXT PRIMARY KEY,
			public_key TEXT NOT NULL,
			network TEXT NOT NULL,
			issued_by TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			expires_at DATETIME NOT NULL,
			signature TEXT NOT NULL,
			created_at DATETIME NOT NULL
		);

CREATE TABLE opozivi (
			id TEXT PRIMARY KEY,
			vrsta TEXT NOT NULL,
			node_id TEXT NOT NULL,
			public_key TEXT NOT NULL,
			issued_at DATETIME NOT NULL,
			opozvano_at DATETIME NOT NULL,
			opozvao TEXT NOT NULL DEFAULT '',
			potpisnik TEXT NOT NULL DEFAULT '',
			potpis TEXT NOT NULL DEFAULT ''
		);

CREATE TABLE structures (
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
		, station_down_id TEXT NOT NULL DEFAULT '', geometry TEXT NOT NULL DEFAULT '', ima_ustavu INTEGER NOT NULL DEFAULT 0, u_sklopu_id TEXT NOT NULL DEFAULT '', vodotok_druge_strane TEXT NOT NULL DEFAULT '', reverzibilna INTEGER NOT NULL DEFAULT 0, ima_sifon INTEGER NOT NULL DEFAULT 0, sifon_min_cm INTEGER, broj_agregata INTEGER NOT NULL DEFAULT 0, smjer_rada TEXT NOT NULL DEFAULT '', prate_sektori TEXT NOT NULL DEFAULT '', prate_podrucja TEXT NOT NULL DEFAULT '');

CREATE TABLE section_structures (
			id TEXT PRIMARY KEY,
			section_code TEXT NOT NULL REFERENCES sections(code) ON DELETE CASCADE,
			structure_id TEXT NOT NULL REFERENCES structures(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL,
			UNIQUE(section_code, structure_id)
		);

CREATE INDEX idx_structures_area ON structures(area_id);

CREATE INDEX idx_section_structures_section ON section_structures(section_code);

CREATE TABLE readings (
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
		, vrsta_biljeske TEXT NOT NULL DEFAULT '', izdanje TEXT NOT NULL DEFAULT '', sirovo_cm INTEGER, rain_mm REAL, gate_pct INTEGER, preko_objekta TEXT NOT NULL DEFAULT '', led TEXT NOT NULL DEFAULT '', led_posto INTEGER, ag_hours_dalje TEXT NOT NULL DEFAULT '', jedinica TEXT NOT NULL DEFAULT '', kota_cm INTEGER, kota_vrijedi INTEGER NOT NULL DEFAULT 0);

CREATE INDEX idx_readings_station_time ON readings(station_id, measured_at DESC);

CREATE INDEX idx_readings_structure_time ON readings(structure_id, measured_at DESC);

CREATE INDEX idx_readings_source_ref ON readings(source_ref);

CREATE TABLE odbacena_ocitanja (
			id TEXT NOT NULL DEFAULT '',
			letva TEXT NOT NULL,
			kad DATETIME NOT NULL,
			polje TEXT NOT NULL,
			izvor TEXT NOT NULL DEFAULT '',
			opis TEXT NOT NULL DEFAULT '',
			zabiljezeno DATETIME NOT NULL, vrijednost REAL, ispravak TEXT NOT NULL DEFAULT '', ocitanje TEXT NOT NULL DEFAULT '', sirovo_cm INTEGER, vraceno INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, kad, polje, izvor)
		);

CREATE TABLE defense_episodes (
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
		);

CREATE INDEX idx_episodes_section ON defense_episodes(section_code, started_at);

CREATE INDEX idx_episodes_station ON defense_episodes(station_id, started_at);

CREATE INDEX idx_episodes_open ON defense_episodes(ended_at) WHERE ended_at IS NULL;

CREATE TABLE arhiva_ispravci (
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
		);

CREATE INDEX idx_ispravci_niz ON arhiva_ispravci(letva, velicina, korak, vrijeme);

CREATE TABLE arhiva_biljeske (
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
		);

CREATE INDEX idx_biljeske_niz ON arhiva_biljeske(letva, velicina, korak, vrijeme);

CREATE TABLE reading_follows (
			gauge_key TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		);

CREATE TABLE role_modules (
			role TEXT PRIMARY KEY,
			modules TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE user_modules (
			user_id TEXT PRIMARY KEY,
			shown TEXT NOT NULL DEFAULT '',
			hidden TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE TABLE maintained_waters (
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
		);

CREATE TABLE work_items (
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
		);

CREATE TABLE journal_sheets (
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
		);

CREATE TABLE journal_entries (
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
		);

CREATE TABLE journal_izvornici (
			journal_id TEXT PRIMARY KEY,
			otisak TEXT NOT NULL,
			bajtova INTEGER NOT NULL DEFAULT 0,
			vrsta TEXT NOT NULL DEFAULT 'application/pdf',
			sazetak TEXT NOT NULL DEFAULT '',
			updated_at DATETIME NOT NULL
		);

CREATE INDEX idx_journal_sheets_journal ON journal_sheets(journal_id, date);

CREATE INDEX idx_journal_entries_journal ON journal_entries(journal_id, date);

CREATE INDEX idx_journal_entries_water ON journal_entries(maintained_water_id);

CREATE INDEX idx_maintained_waters_area ON maintained_waters(area_id);

CREATE INDEX idx_maintained_waters_water ON maintained_waters(watercourse_code);

CREATE INDEX idx_work_items_area ON work_items(area_id);

CREATE INDEX idx_users_username ON users(username);

CREATE INDEX idx_duties_user ON duties(user_id);

CREATE INDEX idx_duties_sector ON duties(sector_id);

CREATE INDEX idx_duties_area ON duties(area_id);

CREATE INDEX idx_duties_active ON duties(is_active);

CREATE INDEX idx_sessions_user ON sessions(user_id);

CREATE INDEX idx_sync_log_created ON sync_log(created_at);

CREATE INDEX idx_sections_area ON sections(area_id);

CREATE INDEX idx_sections_sector ON sections(sector_id);

CREATE INDEX idx_municipalities_county ON municipalities(county_id);

CREATE INDEX idx_settlements_municipality ON settlements(municipality_id);

CREATE INDEX idx_settlements_county ON settlements(county_id);

CREATE INDEX idx_sec_terr_section ON section_territories(section_code);

CREATE INDEX idx_sec_terr_muni ON section_territories(municipality_id);

CREATE INDEX idx_stations_code ON stations(code);

CREATE INDEX idx_stations_watercourse ON stations(watercourse);

CREATE INDEX idx_sec_stat_section ON section_stations(section_code);

CREATE INDEX idx_sec_stat_station ON section_stations(station_id);

CREATE INDEX idx_watercourses_name ON watercourses(name);

CREATE TABLE record_versions (
	version_id TEXT PRIMARY KEY,
	entity TEXT NOT NULL,
	entity_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	supersedes TEXT NOT NULL DEFAULT '',
	archived INTEGER NOT NULL DEFAULT 0,
	payload TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	schema_version INTEGER NOT NULL DEFAULT 1,
	channel TEXT NOT NULL DEFAULT '',
	potpis TEXT NOT NULL DEFAULT '',
	kljuc_autora TEXT NOT NULL DEFAULT '',
	primljeno DATETIME
);

CREATE INDEX idx_versions_entity ON record_versions(entity, entity_id, version_id);

CREATE INDEX idx_versions_node ON record_versions(node_id, version_id);

CREATE INDEX idx_versions_shema ON record_versions(entity, schema_version) WHERE schema_version > 1;

CREATE INDEX idx_versions_arhivirane ON record_versions(entity, entity_id, version_id) WHERE archived = 1;

CREATE INDEX idx_versions_channel ON record_versions(node_id, channel, version_id);

CREATE INDEX idx_versions_po_kanalu ON record_versions(channel, node_id, version_id);

CREATE INDEX idx_versions_entitet_verzija ON record_versions(entity, version_id);

CREATE INDEX idx_readings_channel ON readings(channel);

CREATE INDEX idx_odbacena_ocitanje ON odbacena_ocitanja(ocitanje);

CREATE INDEX idx_readings_uredjaj ON readings(station_id, measured_at, level_cm, source)
			WHERE level_cm IS NOT NULL AND source <> 'RUČNO';

CREATE INDEX idx_mts_promet_prema ON mts_promet(prema_skladiste_id, prema_area_id) WHERE kolicina < 0;

CREATE TABLE "journals" (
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
			zakljuceno_at DATETIME
		);

CREATE INDEX idx_journals_area ON journals(area_id);

CREATE INDEX idx_journals_centar ON journals(centar_sektor, centar_podrucje);

CREATE INDEX idx_readings_kota ON readings(station_id) WHERE kota_cm IS NOT NULL;

CREATE INDEX idx_readings_jedinica ON readings(station_id, measured_at) WHERE jedinica <> '';

