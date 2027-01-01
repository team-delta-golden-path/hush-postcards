// Hush sends postcards that only one person can read.
//
// It is five small services in one program: orders, payments, press, courier and the
// gateway that the internet talks to. They only speak to each other over HTTP and one
// queue, never by calling each other's code.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"

	"github.com/team-delta-golden-path/hush/internal/blob"
	"github.com/team-delta-golden-path/hush/internal/config"
	"github.com/team-delta-golden-path/hush/internal/courier"
	"github.com/team-delta-golden-path/hush/internal/gateway"
	"github.com/team-delta-golden-path/hush/internal/orders"
	"github.com/team-delta-golden-path/hush/internal/payments"
	"github.com/team-delta-golden-path/hush/internal/press"
	"github.com/team-delta-golden-path/hush/internal/queue"
	"github.com/team-delta-golden-path/hush/internal/service"
	"github.com/team-delta-golden-path/hush/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	where := config.Load()
	var (
		jobs   queue.Queue
		bucket blob.Bucket
		cards  store.Cards
		ledger store.Ledger
	)
	if where.UseAWS {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(where.Region))
		if err != nil {
			return err
		}
		cfg.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired // or every read of a print logs a note
		table := store.NewDynamo(cfg, where.ResourceName())
		jobs, bucket, cards, ledger = queue.NewSQS(cfg, where.ResourceName()), blob.NewS3(cfg, where.BucketPrefix()), table, table
	} else {
		table := store.NewMemory()
		jobs, bucket, cards, ledger = queue.NewMemory(), &blob.Memory{}, table, table
	}

	ordersService := service.New("orders", "127.0.0.1:9101")
	paymentsService := service.New("payments", "127.0.0.1:9102")
	pressService := service.New("press", "127.0.0.1:9103")
	courierService := service.New("courier", "127.0.0.1:9104")
	orders.Register(ordersService, cards, jobs)
	payments.Register(paymentsService, ledger)
	press.Register(pressService, bucket)
	services := []*service.Service{ordersService, paymentsService, pressService, courierService}
	for _, s := range services {
		if err := s.Start(); err != nil {
			return err
		}
	}

	worker := courier.Courier{Service: courierService, Jobs: jobs, Orders: ordersService.URL(), Payments: paymentsService.URL(), Press: pressService.URL()}
	var working sync.WaitGroup
	working.Go(func() { worker.Run(ctx) })

	front := gateway.Gateway{
		Environment: where.Environment, Orders: ordersService.URL(), Press: pressService.URL(),
		Services: services, Closable: []string{"payments", "press", "courier"}, Jobs: jobs,
	}
	server := &http.Server{
		Addr: ":8080", Handler: front.Handler(ctx), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("hush is open", "address", server.Addr, "environment", where.Environment, "aws", where.UseAWS)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// Stop taking requests, finish the jobs in hand, then stop the services they use.
	slog.Info("closing")
	closing, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(closing); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	working.Wait()
	for _, s := range services {
		s.Stop()
	}
	return nil
}
