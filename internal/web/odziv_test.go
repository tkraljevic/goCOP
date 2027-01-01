package web

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	web "gocop/web"
)

// Svaka stranica u ljusci učitava odziv na klik, da pritisnuti gumb odmah
// pokaže da je primljen i da se obrazac ne pošalje dvaput.
func TestOdzivUSkoljci(t *testing.T) {
	html := iscrtajSkoljku(t, DashboardViewData{ActiveNav: "registers"})
	if !strings.Contains(html, `js/odziv.js`) {
		t.Fatal("ljuska ne učitava js/odziv.js")
	}
}

// Preuzimanje bez nastavka u adresi mora biti označeno, inače bi gumb ostao
// zauzet dok stranica stoji.
func TestOdzivPreuzimanjaBezNastavka(t *testing.T) {
	for datoteka, trazi := range map[string]string{
		"templates/baza.html":        `action="/administracija/baza/izvoz" class="baz-obrazac" data-preuzimanje`,
		"templates/posta_pismo.html": `href="/posta/privitak?id={{.ID | urlquery}}" data-preuzimanje`,
	} {
		b, err := fs.ReadFile(web.Files, datoteka)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), trazi) {
			t.Errorf("%s: preuzimanje nije označeno (%s)", datoteka, trazi)
		}
	}
	js, err := fs.ReadFile(web.Files, "static/js/odziv.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, nastavak := range []string{"xlsx", "pdf", "csv", "cop", "pem", "txt"} {
		if !strings.Contains(string(js), nastavak) {
			t.Errorf("odziv.js ne prepoznaje preuzimanje .%s", nastavak)
		}
	}
}

// Kad odgovor kasni, poruka kaže što čovjek vidi: učitavanje, spremanje ili
// obradu (brisanje), a ne što program radi iznutra (Odluke (3. 11. 2026.)).
func TestOdzivPorukeKadKasni(t *testing.T) {
	js, err := fs.ReadFile(web.Files, "static/js/odziv.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, poruka := range []string{
		"Učitavanje traje dulje nego obično…", "Spremanje traje dulje nego obično…",
		"Obrada traje dulje nego obično…", "Odgovor nije stigao. Provjeri vezu i pokušaj ponovno.",
	} {
		if !strings.Contains(string(js), poruka) {
			t.Errorf("odziv.js nema poruku %q", poruka)
		}
	}
}

// Odziv se učitava prije ostalih skripti, jer one zovu window.odziv već pri
// pokretanju; filtar koji se šalje sam (form.submit()) i radnje koje skripta
// šalje sama također pokazuju da rade, a stranice koje skripta otvara idu
// kroz odziv.idi i odziv.ponovno, ne izravno.
func TestOdzivZaSkripte(t *testing.T) {
	html := iscrtajSkoljku(t, DashboardViewData{ActiveNav: "registers"})
	if o, a := strings.Index(html, "js/odziv.js"), strings.Index(html, "js/app.js"); o < 0 || a < 0 || o > a {
		t.Error("odziv.js se ne učitava prije app.js")
	}
	js, err := fs.ReadFile(web.Files, "static/js/odziv.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, trazi := range []string{"HTMLFormElement.prototype.submit = function", "window.odziv = {", "idi: function", "ponovno: function", "gumb: function", "traka: function"} {
		if !strings.Contains(string(js), trazi) {
			t.Errorf("odziv.js nema %q", trazi)
		}
	}
	for _, datoteka := range []string{"settings.html", "sinkronizacija.html", "watercourse_detail.html", "izvjesce_form.html", "sektorsko_form.html", "prognoze_vrijeme.html"} {
		b, err := fs.ReadFile(web.Files, "templates/"+datoteka)
		if err != nil {
			t.Fatal(err)
		}
		for _, izravno := range []string{"location.reload()", "location.href =", "location.href="} {
			if strings.Contains(string(b), izravno) {
				t.Errorf("%s otvara stranicu bez odziva (%s)", datoteka, izravno)
			}
		}
	}
}

// Fotografije na slaboj mreži putuju dulje od 45 s, a drugi pritisak bi slanje
// počeo ispočetka. Gumb zato ostaje zauzet dok osoba slanje sama ne prekine.
func TestGumbOstajeZauzetDokSeSaljuFotografije(t *testing.T) {
	pustiProbuOdziva(t, "", "testdata/odziv_proba.js")
}

// Safari i preglednici na iPhoneu prestanu crtati stranicu čim krene
// otvaranje sljedeće, pa se traka nije ni pojavila. Ondje odlazak pričeka da
// se traka nacrta, a drugdje poveznica radi kao i prije.
func TestTrakaSeNacrtaPrijeOdlaskaSaStranice(t *testing.T) {
	for _, staje := range []string{"true", "false"} {
		t.Run("staje="+staje, func(t *testing.T) {
			pustiProbuOdziva(t, "const STAJE = "+staje+";\n", "testdata/odziv_odlazak_proba.js")
		})
	}
}

// Poruka da slanje traje i gumb „Prekini slanje” dolaze tek nakon 15 i 45
// sekundi, a Safari i preglednici na iPhoneu tada više ne crtaju stranicu.
// Ondje se zato nacrtaju odmah, nevidljive, i pokažu se na vrijeme.
func TestPorukeOSporomSlanjuNacrtanePrijeOdlaska(t *testing.T) {
	for _, staje := range []string{"true", "false"} {
		t.Run("staje="+staje, func(t *testing.T) {
			pustiProbuOdziva(t, "const STAJE = "+staje+";\n", "testdata/odziv_najava_proba.js")
		})
	}
	css, err := fs.ReadFile(web.Files, "static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".odziv-najava { opacity: 0; pointer-events: none;") {
		t.Error("najavljena poruka vidi se prije vremena ili hvata dodir namijenjen pravoj")
	}
}

// Poslije odlaska Safari dalje miče samo ono što se pomiče transformom i već
// se miče, pa traku ne smije micati left ni širina, ni smije čekati odgodu.
func TestTrakuMiceSamoTransform(t *testing.T) {
	css, err := fs.ReadFile(web.Files, "static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	_, pomak, ima := strings.Cut(string(css), "@keyframes odziv-traka {")
	pomak, _, _ = strings.Cut(pomak, "\n")
	if !ima || strings.Count(pomak, "transform:") != 2 || strings.Contains(pomak, "left") || strings.Contains(pomak, "width") {
		t.Errorf("pomak trake: %q", pomak)
	}
	if !strings.Contains(string(css), ".odziv-traka.aktivna::before { will-change: transform; animation: odziv-traka 1.1s ease-in-out infinite; }") {
		t.Error("traka se ne miče čim se uključi")
	}
}

// pustiProbuOdziva izvede odziv.js u probi iz testdata; uvod ide ispred nje
func pustiProbuOdziva(t *testing.T, uvod, datoteka string) {
	t.Helper()
	js, err := fs.ReadFile(web.Files, "static/js/odziv.js")
	if err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	proba, err := os.ReadFile(datoteka)
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "proba.js")
	if err := os.WriteFile(put, []byte(uvod+string(proba)+"\nfunction SKRIPTA() {\n"+string(js)+"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}

// Svi obrasci i gumbi koji šalju e-poštu označeni su s data-slanje-poste, pa
// im odziv.js poslije 45 s ne oslobađa gumb dok slanje još možda traje.
func TestOdzivSlanjaPosteUObrascima(t *testing.T) {
	for datoteka, trazi := range map[string]string{
		"templates/akt.html":                           `action="/akti/{{$a.ID}}/posalji" id="akt-slanje-obrazac" data-zadrzi-upisano data-slanje-poste="`,
		"templates/posta_novo.html":                    `action="/posta/novo" enctype="multipart/form-data" class="posta-novo" data-slanje-poste="`,
		"templates/administracija_posta.html":          `formaction="/administracija/posta/proba" data-slanje-poste="`,
		"templates/administracija_prijava_izvana.html": `action="/administracija/posta/pin/proba" class="mt-3" data-slanje-poste="`,
	} {
		b, err := fs.ReadFile(web.Files, datoteka)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), trazi) {
			t.Errorf("%s: slanje pošte nije označeno (%s)", datoteka, trazi)
		}
	}
	// Na administracija_posta.html oznaka je samo na gumbu za probno pismo, ne na spremanju postavki
	b, err := fs.ReadFile(web.Files, "templates/administracija_posta.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `action="/administracija/posta" id="posta-obrazac" class="adm-obrazac pos-obrazac" data-slanje-poste`) {
		t.Error("administracija_posta.html: cijeli obrazac postavki ne smije imati data-slanje-poste")
	}
}
