package posta

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// Privitak do 50 MB stigne cijeli, i kad ga poslužitelj prelomi u retke, a za
// veći piše da je prevelik
func TestVelikiPrivitak(t *testing.T) {
	var sadrzaj string
	p, r := zadaniEWS(t, func(string) (int, string) {
		return 200, omot(`<m:GetAttachmentResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetAttachmentResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Attachments>` +
			`<t:FileAttachment><t:Name>sken.pdf</t:Name><t:Content>` + sadrzaj + `</t:Content></t:FileAttachment></m:Attachments></m:GetAttachmentResponseMessage></m:ResponseMessages></m:GetAttachmentResponse>`)
	})
	preuzmi := func(bajtova int, prelomi bool) ([]byte, error) {
		sadrzaj = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'x'}, bajtova))
		if prelomi {
			var b strings.Builder
			for s := sadrzaj; s != ""; {
				n := min(76, len(s))
				b.WriteString(s[:n] + "\r\n")
				s = s[n:]
			}
			sadrzaj = b.String()
		}
		_, podaci, err := PreuzmiPrivitak(context.Background(), p, r, "a1")
		return podaci, err
	}
	for _, c := range []struct {
		bajtova int
		prelomi bool
	}{{5 << 20, false}, {najvecaDatoteka << 20, false}, {najvecaDatoteka << 20, true}} {
		if b, err := preuzmi(c.bajtova, c.prelomi); err != nil || len(b) != c.bajtova {
			t.Errorf("%d bajtova, prijelomi %v: stiglo %d, %v", c.bajtova, c.prelomi, len(b), err)
		}
	}
	for _, n := range []int{najvecaDatoteka<<20 + 1, 60 << 20} {
		if _, err := preuzmi(n, false); err == nil || !strings.Contains(err.Error(), "prevelik") || !strings.Contains(err.Error(), "50 MB") {
			t.Errorf("%d bajtova: %v", n, err)
		}
	}
}

// Odgovor koji nije stigao do kraja i onaj preko granice su greška
func TestProcitajOdgovor(t *testing.T) {
	if b, err := procitajOdgovor(strings.NewReader("cijelo"), 6); err != nil || string(b) != "cijelo" {
		t.Errorf("točno do granice: %q %v", b, err)
	}
	if _, err := procitajOdgovor(strings.NewReader("previše"), 3); !errors.Is(err, errPrevelikOdgovor) {
		t.Errorf("preko granice: %v", err)
	}
	prekid := io.MultiReader(strings.NewReader("pola"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := procitajOdgovor(prekid, 100); err == nil || !strings.Contains(err.Error(), "nije stigao do kraja") {
		t.Errorf("prekid: %v", err)
	}
}

// Kad poslužitelj ne primi preveliko pismo, poruka to i kaže
func TestPrevelikoPismo(t *testing.T) {
	p, r := zadaniEWS(t, func(string) (int, string) { return 413, "" })
	if _, err := ProcitajPismo(context.Background(), p, r, "a1"); err == nil || !strings.Contains(err.Error(), "ne prima tako veliko pismo") {
		t.Errorf("413: %v", err)
	}
}
