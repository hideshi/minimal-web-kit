package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
)

type Server struct {
	cfg      *Config
	store    store.SessionStore
	features *features.Registry
	logger   *slog.Logger
}

func NewServer(cfg *Config, s store.SessionStore, reg *features.Registry, logger *slog.Logger) *Server {
	return &Server{
		cfg:      cfg,
		store:    s,
		features: reg,
		logger:   logger,
	}
}

// RunStartup は、機能どうしをつないだ後、待ち受けの前の処理を実行します。
func RunStartup(ctx context.Context, reg *features.Registry, logger *slog.Logger) error {
	if reg == nil {
		return nil
	}
	for _, f := range reg.All() {
		if sf, ok := f.(features.StartupFeature); ok {
			if err := sf.Startup(ctx); err != nil {
				logger.Error("feature startup failed", slog.String("feature", f.Name()))
				return fmt.Errorf("startup feature %s: %w", f.Name(), err)
			}
		}
	}
	return nil
}

func (s *Server) Run() error {
	// 各機能の初期化（DBマイグレーション等）
	if s.features != nil && s.store.DB() != nil {
		for _, f := range s.features.All() {
			if err := f.Init(s.store.DB()); err != nil {
				s.logger.Error("feature init failed", slog.String("feature", f.Name()))
				return fmt.Errorf("init feature %s: %w", f.Name(), err)
			}
			s.logger.Info("feature initialized", slog.String("feature", f.Name()))
		}
	}

	// 起動時GC: 停止中に期限切れとなった放置セッションを一掃
	if count, err := s.store.PurgeExpiredSessions(context.Background(), s.cfg.GCSessionAge); err != nil {
		s.logger.Error("startup gc expired sessions failed")
	} else if count > 0 {
		s.logger.Info("startup gc expired sessions purged", slog.Int64("count", count))
	}
	s.purgeFeatures("startup")

	httpHandler, err := BuildRoutes(s.store, s.features, s.cfg.SecureCookie, s.logger)
	if err != nil {
		return err
	}
	if err := RunStartup(context.Background(), s.features, s.logger); err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:         s.cfg.Addr,
		Handler:      httpHandler,
		ReadTimeout:  s.cfg.ReadTimeout,
		WriteTimeout: s.cfg.WriteTimeout,
		IdleTimeout:  s.cfg.IdleTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// GC と裏の処理は、同じ WaitGroup で待つ。停止の時は、HTTP の停止と同じ期限の中でだけ待つ（PAGES-INV-26）
	var wg sync.WaitGroup
	StartBackground(ctx, s.features, &wg)

	// 放置セッションGCゴルーチンの起動
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(s.cfg.GCInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				count, err := s.store.PurgeExpiredSessions(context.Background(), s.cfg.GCSessionAge)
				if err != nil {
					s.logger.Error("gc expired sessions failed")
				} else if count > 0 {
					s.logger.Info("gc expired sessions purged", slog.Int64("count", count))
				}
				s.purgeFeatures("periodic")
			}
		}
	}()

	// HTTPサーバーの非同期リッスン
	serverErr := make(chan error, 1)
	go func() {
		s.logger.Info("server starting", slog.String("addr", s.cfg.Addr))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	var runErr error
	select {
	case err := <-serverErr:
		runErr = fmt.Errorf("server error: %w", err)
	case <-ctx.Done():
		s.logger.Info("shutdown signal received, closing gracefully...")
	}
	stop() // 待ち受けの失敗でも、GC と裏の処理を止める

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if runErr == nil {
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			s.logger.Error("server shutdown error")
		}
	}

	if !WaitUntil(shutdownCtx, &wg) {
		s.logger.Error("background tasks did not stop in time")
	}
	if runErr != nil {
		return runErr
	}
	s.logger.Info("server stopped successfully")
	return nil
}

// shutdownTimeout は、停止の時に、HTTP の停止と、GC・裏の処理の終わりを待つ共通の期限です。
const shutdownTimeout = 10 * time.Second

// StartBackground は、BackgroundFeature を実装する機能の Run を、ctx が取り消されるまで動かします。
// 全部の機能の Init・配線・Startup の後、待ち受けの前に呼びます。サブコマンドの実行では呼びません。
// 不変条件: PAGES-INV-26
func StartBackground(ctx context.Context, reg *features.Registry, wg *sync.WaitGroup) {
	if reg == nil {
		return
	}
	for _, f := range reg.All() {
		if bf, ok := f.(features.BackgroundFeature); ok {
			wg.Add(1)
			go func() {
				defer wg.Done()
				bf.Run(ctx)
			}()
		}
	}
}

// WaitUntil は、wg を ctx の期限まで待ちます。期限までに終われば true です。期限なしで待ちません。
func WaitUntil(ctx context.Context, wg *sync.WaitGroup) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// purgeFeatures は PurgeFeature を実装する各機能の期限切れデータ削除を呼び出します。
// エラーの内容は記録せず、機能名と固定のメッセージのみを記録します。
func (s *Server) purgeFeatures(trigger string) {
	if s.features == nil || s.store.DB() == nil {
		return
	}
	for _, f := range s.features.All() {
		if p, ok := f.(features.PurgeFeature); ok {
			if err := p.Purge(context.Background()); err != nil {
				s.logger.Error("feature purge failed", slog.String("feature", f.Name()), slog.String("trigger", trigger))
			}
		}
	}
}
