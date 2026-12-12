package peers_test

import (
	"context"
	"crypto/ed25519"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/razmjenarijecima"
)

// oblikOtiska je oblik otiska ključa čvora na aktu: tri skupine po četiri
// znaka, velikim slovima
var oblikOtiska = regexp.MustCompile(`^[0-9A-F]{4} [0-9A-F]{4} [0-9A-F]{4}$`)

func kljucMreze(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return razmjena.PublicKeyString(pub)
}

// Otisak je stalan za isti ključ, različit za različite ključeve, u obliku
// otiska ključa čvora, a bez ključa ga nema
func TestOtisakKljucaMreze(t *testing.T) {
	k1, k2 := kljucMreze(t), kljucMreze(t)
	o1 := peers.OtisakKljucaMreze(k1)
	if !oblikOtiska.MatchString(o1) {
		t.Fatalf("otisak %q nije u obliku XXXX XXXX XXXX", o1)
	}
	if o := peers.OtisakKljucaMreze(k1); o != o1 {
		t.Fatalf("isti ključ, različit otisak: %q i %q", o1, o)
	}
	if o2 := peers.OtisakKljucaMreze(k2); o2 == o1 {
		t.Fatalf("dva ključa, isti otisak %q", o1)
	}
	// isti oblik i sažetak kao otisak ključa čvora na aktu (models.Akt.OtisakKljuca)
	if o := peers.OtisakKljucaMreze("javni-kljuc"); o != "8A02 A260 EFDF" {
		t.Fatalf("otisak poznatog teksta: %q", o)
	}
	if o := peers.OtisakKljucaMreze(""); o != "" {
		t.Fatalf("bez ključa otisak mora biti prazan: %q", o)
	}
	var bez *peers.Network
	if o := bez.Otisak(); o != "" {
		t.Fatalf("bez mreže otisak mora biti prazan: %q", o)
	}
	if o := (&peers.Network{Name: "Hrvatske vode", PublicKey: k1}).Otisak(); o != o1 {
		t.Fatalf("otisak mreže %q, a ključa %q", o, o1)
	}
}

// Dvije mreže istog naziva imaju različit otisak, a računalo primljeno
// uparivanjem pokazuje otisak mreže koja ga je primila: u poruci i u
// ishodu, isti kao na računalu koje ga je primilo
func TestUparivanjePokazujeOtisakMreze(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	ured := startNode(t, ctx, "cop-osijek")
	susjed := startNode(t, ctx, "cop-susjedni")
	laptop := startNode(t, ctx, "laptop-vinkovci")
	founder(t, ctx, ured, "Hrvatske vode")
	founder(t, ctx, susjed, "Hrvatske vode")

	otisak := ured.svc.NetworkInfo().Otisak()
	if !oblikOtiska.MatchString(otisak) {
		t.Fatalf("otisak mreže %q", otisak)
	}
	if drugi := susjed.svc.NetworkInfo().Otisak(); drugi == otisak {
		t.Fatalf("dvije mreže istog naziva imaju isti otisak %q", otisak)
	}

	outUred, outLaptop := pairIshod(t, ctx, ured, laptop)
	if !outLaptop.Member || outLaptop.OtisakMreze != otisak || outLaptop.Ishod != peers.IshodUsaoUMrezu || outLaptop.Mreza != "Hrvatske vode" {
		t.Fatalf("laptop mora biti primljen s otiskom %q: %+v", otisak, outLaptop)
	}
	want := `Računalo je primljeno u mrežu "Hrvatske vode" (otisak ` + otisak + `). Provjeri da drugo računalo pokazuje isti otisak. ` +
		`Ako se razlikuje, ne upisuj ništa na ovo računalo i javi administratoru.`
	if razmjenarijecima.Uparivanje(outLaptop) != want {
		t.Fatalf("poruka na laptopu:\n%q\nočekivano:\n%q", razmjenarijecima.Uparivanje(outLaptop), want)
	}
	if got := laptop.svc.NetworkInfo().Otisak(); got != otisak {
		t.Fatalf("laptop nakon primanja pokazuje otisak %q, ured %q", got, otisak)
	}
	wantUred := `Računalo laptop-vinkovci je primljeno u mrežu "Hrvatske vode" (otisak ` + otisak + `).`
	if !outUred.Primljen || outUred.OtisakMreze != otisak || outUred.Ishod != peers.IshodPrimio || outUred.Racunalo != "laptop-vinkovci" || razmjenarijecima.Uparivanje(outUred) != wantUred {
		t.Fatalf("ured mora javiti primanje s otiskom %q: %+v", otisak, outUred)
	}
}

// Kad drugo računalo nakon uparivanja nije član iste mreže, otisci se ne
// mogu poklopiti, pa ga ishod ne nosi: ni uz grešku o drugoj mreži, ni kad
// je primatelj običan član koji ne smije primati
func TestUparivanjeBezClanstvaBezOtiska(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	ured := startNode(t, ctx, "cop-osijek")
	susjed := startNode(t, ctx, "cop-susjedni")
	laptop := startNode(t, ctx, "laptop-vinkovci")
	tablet := startNode(t, ctx, "tablet-zupanja")
	founder(t, ctx, ured, "Hrvatske vode")
	founder(t, ctx, susjed, "Hrvatske vode")

	// dvije mreže istog naziva: obje strane javljaju drugu mrežu, bez otiska
	outUred, outSusjed := pairIshod(t, ctx, ured, susjed)
	for _, out := range []peers.PairOutcome{outUred, outSusjed} {
		if out.Member || out.OtisakMreze != "" || out.Ishod != peers.IshodGreska || !strings.Contains(razmjenarijecima.Uparivanje(out), "pripada drugoj mreži") {
			t.Fatalf("druga mreža ne smije nositi otisak: %+v", out)
		}
	}

	// laptop je običan član: tablet upari, ali ga ne primi
	pair(t, ctx, ured, laptop)
	if n := laptop.svc.NetworkInfo(); n == nil || n.CanAdmit {
		t.Fatalf("laptop mora biti član bez prava primanja: %+v", n)
	}
	outLaptop, outTablet := pairIshod(t, ctx, laptop, tablet)
	if outLaptop.Member || outLaptop.OtisakMreze != "" || outLaptop.Ishod != peers.IshodNijeClan || !strings.Contains(razmjenarijecima.Uparivanje(outLaptop), "NIJE član mreže") {
		t.Fatalf("laptop ne prima, pa nema otiska: %+v", outLaptop)
	}
	if outTablet.Member || outTablet.OtisakMreze != "" || tablet.svc.NetworkInfo() != nil {
		t.Fatalf("tablet nije primljen, pa nema otiska: %+v", outTablet)
	}
}

// Računalo koje ni nakon uparivanja nije u mreži nema otiska
func TestUparivanjeBezMrezeBezOtiska(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	a := startNode(t, ctx, "laptop-a")
	b := startNode(t, ctx, "laptop-b")
	outA, outB := pairIshod(t, ctx, a, b)
	if outA.OtisakMreze != "" || outB.OtisakMreze != "" || strings.Contains(razmjenarijecima.Uparivanje(outB), "otisak") {
		t.Fatalf("bez mreže nema otiska: A=%+v B=%+v", outA, outB)
	}
}
