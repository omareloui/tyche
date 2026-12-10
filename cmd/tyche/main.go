package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/omareloui/tyche/internal/sqlite"
	"go.uber.org/zap"

	"github.com/omareloui/tyche/internal/badge"
	"github.com/omareloui/tyche/internal/colguess"
	"github.com/omareloui/tyche/internal/config"
	"github.com/omareloui/tyche/internal/costofliving"
	"github.com/omareloui/tyche/internal/fxrate"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/merchantguess"
	"github.com/omareloui/tyche/internal/receiptocr"
	"github.com/omareloui/tyche/internal/repository"
	"github.com/omareloui/tyche/internal/router"
	"github.com/omareloui/tyche/internal/sanitizer"
	"github.com/omareloui/tyche/internal/seeder"
	"github.com/omareloui/tyche/internal/shareddb"
	"github.com/omareloui/tyche/internal/smsguess"
	"github.com/omareloui/tyche/internal/smstemplates"
	"github.com/omareloui/tyche/internal/splitguess"
	"github.com/omareloui/tyche/internal/sqlguess"
	"github.com/omareloui/tyche/internal/statementocr"
	"github.com/omareloui/tyche/internal/taxguess"
	"github.com/omareloui/tyche/internal/marketguess"
	"github.com/omareloui/tyche/internal/tripguess"
	"github.com/omareloui/tyche/internal/txguess"
	"github.com/omareloui/tyche/internal/valid"
	"github.com/omareloui/tyche/internal/vault"
	"github.com/omareloui/tyche/internal/visaguess"
)

// initialFxFetchTimeout bounds the blocking fetch on a fresh shared database.
const initialFxFetchTimeout = 2 * time.Minute

func init() {
	err := godotenv.Load()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Fatal("Error loading .env file")
		}
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	l := logger.Get()
	port := config.GetApplicationPort()

	sharedDB, sharedQ, err := shareddb.Open(config.GetSharedDBPath())
	if err != nil {
		log.Fatalln(err)
	}
	defer sharedDB.Close()

	fxJob := startFxRates(ctx, l, fxrate.NewJob(sharedDB, sharedQ, seeder.CurrencyCodes(), config.GetFxRateFetchInterval()))

	smsTemplates := smstemplates.New(sharedQ)
	if err := smsTemplates.Seed(ctx); err != nil {
		log.Fatalln(err)
	}
	if err := smsTemplates.Load(ctx); err != nil {
		log.Fatalln(err)
	}

	vaults := vault.New(sharedDB, sharedQ, vault.DefaultKDFParams)
	if err := vaults.Load(ctx); err != nil {
		log.Fatalln(err)
	}

	repo := repository.New(vaults, sharedQ)
	repo.RemoveConsoleSnapshots()
	if err := repo.LoadDeleted(ctx); err != nil {
		log.Fatalln(err)
	}
	valid := valid.New()
	sani := sanitizer.New()
	pub, priv, subject := config.GetVAPIDKeys()
	badges := badge.NewNotifier(sharedQ, repo.GetBadgeCounts, badge.Config{PublicKey: pub, PrivateKey: priv, Subject: subject})
	if err := badges.Load(ctx); err != nil {
		log.Fatalln(err)
	}
	go badges.RunReposts(ctx)
	h := handler.New(repo, valid, sani, fxJob, smsTemplates, badges)
	h.SetCostOfLiving(startCostOfLiving(ctx, l, costofliving.NewJob(sharedDB, sharedQ, config.GetColFetchInterval())))
	// Parcels are checked in the background, politely (parceltrack.Tracker).
	parcels := parceltrack.NewService(sharedQ, parceltrack.NewTracker(parceltrack.NewA1Post(), parceltrack.NewFourPX()))
	go parcels.Run(ctx)
	h.SetParcels(parcels)
	// A nil *Client in the interface would read as on.
	if ocrCfg := config.GetReceiptOCR(); ocrCfg.APIKey != "" {
		h.SetReceiptOCR(receiptocr.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel), ocrCfg)
		h.SetSMSGuess(smsguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetColGuess(colguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetTaxGuess(taxguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetVisaGuess(visaguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetTripGuess(tripguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetMarketGuess(marketguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		// on every ingest with unknown merchants: a cheap model fits
		h.SetMerchantGuess(merchantguess.New(ocrCfg.APIKey, cmp.Or(ocrCfg.MerchantModel, ocrCfg.Model), cmp.Or(ocrCfg.MerchantThinkingLevel, ocrCfg.ThinkingLevel)))
		h.SetTxGuess(txguess.New(ocrCfg.APIKey, cmp.Or(ocrCfg.QuickModel, ocrCfg.Model), ocrCfg.ThinkingLevel))
		h.SetSplitGuess(splitguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetSQLGuess(sqlguess.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
		h.SetStatementReader(statementocr.New(ocrCfg.APIKey, ocrCfg.Model, ocrCfg.ThinkingLevel))
	} else {
		h.SetReceiptOCR(nil, ocrCfg)
	}

	srv := http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: router.New(h),
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			l.Error("failed to shut down the server", zap.Error(err))
		}
	}()

	log.Printf("Starting to listen on http://localhost:%d\n", port)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatalln(err)
	}
}

// startFxRates loads the stored rates and runs the job in the background. On
// a fresh database it fetches first, so conversions never start out as 0.
func startFxRates(ctx context.Context, l *zap.Logger, job *fxrate.Job) *fxrate.Job {
	if err := job.Load(ctx); err != nil {
		l.Error("failed to load the fx rates", zap.Error(err))
	}

	if info, err := job.Info(ctx); err == nil && info.Pairs == 0 {
		l.Info("no stored fx rates, fetching them before serving")
		fetchCtx, cancel := context.WithTimeout(ctx, initialFxFetchTimeout)
		if err := job.RunOnce(fetchCtx); err != nil {
			l.Error("failed the initial fx rates fetch", zap.Error(err))
		}
		cancel()
	}

	go job.Run(ctx)
	return job
}

// startCostOfLiving loads the stored price data and runs the job in the
// background, which fetches them right away when there are none (the
// calculator says so meanwhile).
func startCostOfLiving(ctx context.Context, l *zap.Logger, job *costofliving.Job) *costofliving.Job {
	if err := job.Load(ctx); err != nil {
		l.Error("failed to load the cost of living data", zap.Error(err))
	}
	go job.Run(ctx)
	return job
}
