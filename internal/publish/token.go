package publish

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"
)

const publishScope = "extensions:publish"

type Token struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

func (s Store) Tokens(ctx context.Context) ([]Token, error) {
	var all []Token
	if err := s.call(ctx, http.MethodGet, s.clients(), nil, &all); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(t Token) bool { return t.RevokedAt != nil || !slices.Contains(t.Scopes, publishScope) }), nil
}

func (s Store) CreateToken(ctx context.Context, name string) (string, error) {
	have, err := s.Tokens(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(have, func(t Token) bool { return t.Name == name }) {
		return "", fmt.Errorf("you already have a token named %s. Choose another name, or revoke it first", name)
	}
	var made struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err = s.call(ctx, http.MethodPost, s.clients(), map[string]any{"name": name, "scopes": []string{publishScope}}, &made); err != nil {
		return "", err
	}
	return made.ClientID + ":" + made.ClientSecret, nil
}

func (s Store) RevokeToken(ctx context.Context, name string) error {
	have, err := s.Tokens(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(have, func(t Token) bool { return t.Name == name })
	if at < 0 {
		return fmt.Errorf("you have no token named %s", name)
	}
	return s.call(ctx, http.MethodDelete, s.clients()+"/"+have[at].ID, nil, nil)
}
