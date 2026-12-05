package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// The Spend page: what OpenCode's calls cost per day and model, and each
// OpenCode seat's credit (OpenRouter's balance), from the local agent-quotas
// daemon (GET /v1/spend, read from OpenCode's own database). Money is the
// user's own data: it is only served to this dashboard, never stored.

// spendResponse is GET api/spend: Spend is agent-quotas' document as it is;
// without it, Message says why.
type spendResponse struct {
	Available bool            `json:"available"`
	Message   string          `json:"message,omitempty"`
	Spend     json.RawMessage `json:"spend,omitempty"`
	// Hub says whether the hub desk's account-wide readings are in Spend
	// (a desk that is not the hub asks it; see spendhub.go).
	Hub *spendHub `json:"hub,omitempty"`
}

const spendTimeout = 20 * time.Second

func (s *server) apiSpend(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 120 {
			http.Error(w, "days must be 1..120", http.StatusBadRequest)
			return
		}
		days = n
	}
	app, _, _ := s.userApp()
	writeJSON(w, app.spendWithHub(r.Context(), days))
}

func (a *App) spend(ctx context.Context, days int) spendResponse {
	client, err := a.keeperClient()
	if err != nil {
		return spendResponse{Message: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, spendTimeout)
	defer cancel()
	raw, err := client.Spend(ctx, days)
	var api keeper.APIError
	switch {
	case err == nil:
		return spendResponse{Available: true, Spend: raw}
	case errors.Is(err, keeper.ErrUnavailable):
		return spendResponse{Message: err.Error()}
	case errors.As(err, &api) && api.Status == http.StatusNotFound:
		return spendResponse{Message: "this agent-quotas is too old to report spend; update it"}
	}
	return spendResponse{Message: err.Error()}
}
