package pomocnik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Bez polja razmisljanje upit izričito traži odgovor bez razmišljanja, a s
// njim razmišljanje i veću granicu izlaza. Razmišljanje ranijeg koraka ide
// natrag modelu uz njegovu poruku, kao u retcima za učenje (uvjeti AI
// TRENINGA, 5. 12. 2026.).
func TestRazmisljanjeUUpitu(t *testing.T) {
	var tijela []map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var o map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		tijela = append(tijela, o)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Gotovo."}}]}`))
	}))
	defer srv.Close()
	poruke := []Poruka{{Role: "user", Content: "Koliko je voda?"},
		{Role: "assistant", ReasoningContent: "Treba pogledati očitanja.", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{}`)}},
		{Role: "tool", ToolCallID: "1", Content: `{"level_cm":312}`}}

	for _, c := range []struct {
		razmisljanje bool
		kwargs       string
		tokena       string
	}{
		{false, `{"enable_thinking":false}`, "1500"},
		{true, `{"enable_thinking":true}`, "2048"},
	} {
		tijela = nil
		m, err := NoviModelAPI(PostavkeModela{Adresa: srv.URL + "/v1", Model: "probni", Razmisljanje: c.razmisljanje}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Odgovori(context.Background(), poruke, nil, AlatObavezan); err != nil {
			t.Fatal(err)
		}
		o := tijela[0]
		if _, ima := o["tool_choice"]; ima {
			t.Errorf("tool_choice bez alata: %s", o["tool_choice"])
		}
		if string(o["chat_template_kwargs"]) != c.kwargs || string(o["max_tokens"]) != c.tokena {
			t.Errorf("razmišljanje %v: chat_template_kwargs %s, max_tokens %s", c.razmisljanje, o["chat_template_kwargs"], o["max_tokens"])
		}
		var poslano []Poruka
		if err := json.Unmarshal(o["messages"], &poslano); err != nil || len(poslano) != 3 ||
			poslano[1].ReasoningContent != "Treba pogledati očitanja." {
			t.Errorf("razmišljanje ranijeg koraka nije poslano natrag: %s", o["messages"])
		}
	}

	// petlja razgovora čuva razmišljanje uz poruku s pozivima alata
	lm := &lazniModel{odgovori: []Poruka{
		{Role: "assistant", ReasoningContent: "Prvo očitanja.", ToolCalls: []PozivAlat{poziv("1", "get_readings", `{}`)}},
		tekstModela("Voda je 312 cm."),
	}}
	r, k, _, _ := probniRazgovor(t, lm)
	if _, err := r.Pitaj(context.Background(), k, "Koliko je voda?", nil); err != nil {
		t.Fatal(err)
	}
	drugi := lm.upiti[1]
	if drugi[2].Role != "assistant" || drugi[2].ReasoningContent != "Prvo očitanja." {
		t.Errorf("drugi upit nema razmišljanje prvog koraka: %+v", drugi[2])
	}
}

// Postavka razmisljanje čita se iz datoteke i upisuje natrag
func TestPostavkaRazmisljanje(t *testing.T) {
	mapa := t.TempDir()
	if err := ZapisiPostavkeModela(mapa, PostavkeModela{Adresa: "http://127.0.0.1:1/v1", Model: "m", Razmisljanje: true}); err != nil {
		t.Fatal(err)
	}
	p, ok, err := UcitajPostavkeModela(mapa)
	if err != nil || !ok || !p.Razmisljanje {
		t.Errorf("postavke %+v, %v, %v", p, ok, err)
	}
}
