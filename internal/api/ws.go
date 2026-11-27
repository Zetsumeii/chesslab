package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Zetsumeii/chesslab/internal/analysis"
	"github.com/Zetsumeii/chesslab/internal/uci"
)

// clientMsg is any message from the frontend.
type clientMsg struct {
	Type    string   `json:"type"`
	ReqID   int64    `json:"req_id"`
	FEN     string   `json:"fen"`
	Engines []string `json:"engines"`

	// analyze_game
	Engine string   `json:"engine"`
	FENs   []string `json:"fens"`
	GameID int64    `json:"game_id"`
	Limit  struct {
		Type  string `json:"type"`
		Value int    `json:"value"`
	} `json:"limit"`
}

const (
	wsReadLimit    = 1 << 20 // a full game's positions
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
	live := analysis.NewLive(s.registry.Engines(), s.db, s.log, send)
	var (
		jobCancel context.CancelFunc // only touched by the read loop
		jobs      sync.WaitGroup
	)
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
		cancel() // unblocks senders and cancels the job before waiting
		live.Close()
		jobs.Wait()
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
		case "analyze_game":
			req := analysis.JobRequest{
				ReqID: msg.ReqID, Engine: msg.Engine, FENs: msg.FENs, GameID: msg.GameID,
				Limit: uci.Limit{Kind: msg.Limit.Type, Value: msg.Limit.Value},
			}
			eng, err := s.jobs.Validate(req)
			if err != nil {
				send(analysis.JobDoneMsg{Type: "job_done", ReqID: msg.ReqID, Status: "error", Message: err.Error()})
				continue
			}
			if jobCancel != nil {
				jobCancel() // one job per connection
			}
			jctx, jcancel := context.WithCancel(ctx)
			jobCancel = jcancel
			jobs.Go(func() {
				defer jcancel()
				s.jobs.Run(jctx, eng, req, send)
			})
		case "cancel_job":
			if jobCancel != nil {
				jobCancel()
			}
		default:
			send(analysis.NewError(msg.ReqID, "", "unknown message type "+msg.Type))
		}
	}
}
