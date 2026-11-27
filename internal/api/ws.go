package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Zetsumeii/chesslab/internal/analysis"
)

// clientMsg is any message from the frontend.
type clientMsg struct {
	Type    string   `json:"type"`
	ReqID   int64    `json:"req_id"`
	FEN     string   `json:"fen"`
	Engines []string `json:"engines"`
}

const (
	wsReadLimit    = 64 << 10
	wsWriteTimeout = 5 * time.Second
	wsQueueSize    = 256
)

// ws serves /ws: one live analysis session per connection.
func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	// Accept verifies that Origin matches Host, so other sites can't
	// connect from the user's browser.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.log.Warn("websocket accept", "err", err)
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(wsReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	out := make(chan any, wsQueueSize)
	send := func(m any) {
		select {
		case out <- m:
		case <-ctx.Done():
		}
	}
	live := analysis.NewLive(s.engines, send)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer cancel()
		for {
			select {
			case m := <-out:
				wctx, wcancel := context.WithTimeout(ctx, wsWriteTimeout)
				err := wsjson.Write(wctx, conn, m)
				wcancel()
				if err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() {
		cancel() // unblocks senders before waiting for them
		live.Close()
		<-writerDone
	}()

	for {
		var msg clientMsg
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			if websocket.CloseStatus(err) == -1 && !errors.Is(err, context.Canceled) {
				s.log.Debug("websocket read", "err", err)
			}
			return
		}
		switch msg.Type {
		case "analyze":
			if err := live.Analyze(msg.ReqID, msg.FEN, msg.Engines); err != nil {
				send(analysis.NewError(msg.ReqID, "", err.Error()))
			}
		case "stop":
			live.Stop()
		default:
			send(analysis.NewError(msg.ReqID, "", "unknown message type "+msg.Type))
		}
	}
}

// engineView is the public view of an engine definition.
type engineView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	ArrowColor string `json:"arrow_color"`
	LimitType  string `json:"limit_type"`
	LimitValue int    `json:"limit_value"`
	MultiPV    int    `json:"multipv"`
	Threads    int    `json:"threads"`
	HashMB     int    `json:"hash_mb"`
}

func (s *Server) listEngines(w http.ResponseWriter, r *http.Request) {
	views := make([]engineView, 0, len(s.engines))
	for _, e := range s.engines {
		d := e.Def()
		views = append(views, engineView{
			ID: d.ID, Name: d.Name, Enabled: d.Enabled, ArrowColor: d.ArrowColor,
			LimitType: string(d.LimitType), LimitValue: d.LimitValue,
			MultiPV: d.MultiPV, Threads: d.Threads, HashMB: d.HashMB,
		})
	}
	writeJSON(w, http.StatusOK, views)
}
