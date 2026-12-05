package service_test

import (
	"context"
	"testing"

	"gocop/internal/repository"
	"gocop/internal/service"
)

// Servis ustroja daje rukovodstvo područja iz repozitorija; bez dužnosti
// rukovoditelja područja popis je prazan, a ne greška
func TestRukovodstvoPodrucjaServis(t *testing.T) {
	o, _ := okolinaSektora(t)
	r, err := service.NewOrgService(repository.NewOrgRepository(o.db, o.rec), nil).RukovodstvoPodrucja(context.Background())
	if err != nil || r == nil {
		t.Errorf("rukovodstvo: %v, %v", r, err)
	}
}
