package razmjenarijecima

import (
	"errors"
	"testing"

	"gocop/internal/peers"
)

// Rečenice uparivanja prepisane su iz peers prije seljenja (master
// b622c507, nakon 0.0.85-alfa) i moraju ostati iste slovo po slovo.
// Poslije su dodani razlog zašto računalo nije primljeno i prekid nakon
// upisa.
func TestRecenicaUparivanja(t *testing.T) {
	otisak := "AB12 CD34 EF56"
	for ime, z := range map[string]struct {
		o    peers.PairOutcome
		want string
	}{
		"ušao u mrežu": {peers.PairOutcome{Ishod: peers.IshodUsaoUMrezu, Mreza: "Hrvatske vode", OtisakMreze: otisak},
			`Računalo je primljeno u mrežu "Hrvatske vode" (otisak AB12 CD34 EF56). Provjeri da drugo računalo pokazuje isti otisak. ` +
				`Ako se razlikuje, ne upisuj ništa na ovo računalo i javi administratoru.`},
		"već član": {peers.PairOutcome{Ishod: peers.IshodVecClan}, "Čvor je već član naše mreže."},
		"primio": {peers.PairOutcome{Ishod: peers.IshodPrimio, Racunalo: "laptop-vinkovci", Mreza: "Hrvatske vode", OtisakMreze: otisak},
			`Računalo laptop-vinkovci je primljeno u mrežu "Hrvatske vode" (otisak AB12 CD34 EF56).`},
		"nije član": {peers.PairOutcome{Ishod: peers.IshodNijeClan, Racunalo: "tablet-zupanja"},
			"Čvor tablet-zupanja je uparen, ali NIJE član mreže — primiti ga može samo nositelj mrežnog ključa ili ovlašteni primatelj."},
		"nije član, s razlogom": {peers.PairOutcome{Ishod: peers.IshodNijeClan, Racunalo: "tablet-zupanja", Greska: errors.New("ovaj čvor ne smije primati članove")},
			"Čvor tablet-zupanja je uparen, ali NIJE član mreže: ovaj čvor ne smije primati članove."},
		"primljen, veza pukla": {peers.PairOutcome{Ishod: peers.IshodPrimljenPrekid, Racunalo: "tablet-zupanja", Mreza: "Hrvatske vode", Greska: errors.New("read tcp 192.0.2.7:4711")},
			`Računalo tablet-zupanja je upisano u mrežu "Hrvatske vode", ali se veza prekinula, pa možda nije dobilo članstvo. Upari ga ponovno. ` +
				`Ako ga ne želiš u mreži, opozovi mu članstvo.`},
		"odbijeno":       {peers.PairOutcome{Ishod: peers.IshodOdbijeno}, "Uparivanje odbijeno ili nepotvrđeno s druge strane."},
		"greška":         {peers.PairOutcome{Ishod: peers.IshodGreska, Greska: errors.New("čvor x pripada drugoj mreži")}, "čvor x pripada drugoj mreži"},
		"greška bez err": {peers.PairOutcome{Ishod: peers.IshodGreska}, ""},
		"bez ishoda":     {peers.PairOutcome{}, ""},
	} {
		if got := Uparivanje(z.o); got != z.want {
			t.Errorf("%s:\n%q\nočekivano:\n%q", ime, got, z.want)
		}
	}
}

// Uz zapis novijeg programa rečenica kaže i što s njim, osim kad uparivanja
// nije ni bilo
func TestRecenicaUparivanjaUzNovijiProgram(t *testing.T) {
	const dopuna = " Podatke o drugom računalu zapisalo je novije izdanje goCOP-a, pa ih ovo računalo ne smije mijenjati. " +
		"Novu adresu zato zna samo ovo računalo, a ostala je neće dobiti. Nadogradi goCOP na ovom računalu, pa računala ponovno upari."
	for ishod, imaDopunu := range map[peers.IshodUparivanja]bool{
		peers.IshodPrimio: true, peers.IshodPrimljenPrekid: true, peers.IshodVecClan: true, peers.IshodNijeClan: true, peers.IshodUsaoUMrezu: true,
		peers.IshodOdbijeno: false, peers.IshodGreska: false, peers.IshodNepoznat: false,
	} {
		o := peers.PairOutcome{Ishod: ishod, Racunalo: "tablet-zupanja", Greska: errors.New("razlog")}
		want := Uparivanje(o)
		if imaDopunu {
			want += dopuna
		}
		o.NovijiProgram = true
		if got := Uparivanje(o); got != want {
			t.Errorf("%d: %q", ishod, got)
		}
	}
}

func TestUvozNovijeg(t *testing.T) {
	if got := UvozNovijeg(peers.UvozPotvrde{Cvorovi: []string{"ured-a"}}); got != "" {
		t.Errorf("bez takvih računala: %q", got)
	}
	const want = "Podatke o nekim računalima zapisalo je novije izdanje goCOP-a, pa ih ovo računalo ne smije mijenjati: ured-a, laptop-b. " +
		"Ako se s njima ne spoji, nadogradi goCOP na ovom računalu, pa ih ponovno upari."
	if got := UvozNovijeg(peers.UvozPotvrde{NovijiProgram: []string{"ured-a", "laptop-b"}}); got != want {
		t.Errorf("%q", got)
	}
}
