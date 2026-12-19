package kafka_consumer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel/trace"

	semconv "go.opentelemetry.io/otel/semconv/v1.30.0"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/otel/tracer"
)

type Config struct {
	Addr        []string `envconfig:"KAFKA_CONSUMER_ADDR" required:"true"`
	Topics      []string `default:"listings"              envconfig:"KAFKA_CONSUMER_TOPICS"`
	Group       string   `default:"listings-group"        envconfig:"KAFKA_CONSUMER_GROUP"`
	UseConsumer bool     `envconfig:"KAFKA_USE_CONSUMER"`
}

type Consumer struct {
	reader *kafka.Reader
	Topics []string
	Group  string
	stop   context.CancelFunc
	done   chan struct{}
}

func New(ctx context.Context, cfg Config) *Consumer {
	r := kafka.NewReader(kafka.ReaderConfig{
		Brokers:        cfg.Addr,
		GroupTopics:    cfg.Topics,
		GroupID:        cfg.Group,
		ErrorLogger:    logger.ErrorLogger(),
		MaxWait:        1 * time.Second,
		CommitInterval: 10 * time.Second,
	})

	_, stop := context.WithCancel(ctx)

	c := &Consumer{
		reader: r,
		Topics: cfg.Topics,
		Group:  cfg.Group,
		stop:   stop,
		done:   make(chan struct{}),
	}

	return c
}

func (c *Consumer) Run(ctx context.Context, buyer *usecase.Buyer) {
	log.Info().Msg("kafka consumer: started")

FOR:
	for {
		// Читаем сообщение из Kafka
		m, err := c.reader.FetchMessage(ctx)
		if err != nil {
			switch {
			case errors.Is(err, context.Canceled):
				log.Warn().Msg("kafka consumer: context canceled")

				break FOR
			case errors.Is(err, io.EOF):
				log.Info().Msg("kafka consumer: FetchMessage")

				break FOR
			}

			log.Error().Err(err).Msg("kafka consumer: FetchMessage")
		}

		topics := strings.Join(c.Topics, ",")
		ctx, span := tracer.Start(ctx, "kafka consumer from ("+topics+")",
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				semconv.MessagingSystemKafka,
				semconv.MessagingDestinationSubscriptionName(topics),
				semconv.MessagingConsumerGroupName(c.Group),
				semconv.MessagingKafkaMessageKey(string(m.Key)),
			),
		)

		var event domain.StreamEvent

		err = json.Unmarshal(m.Value, &event)
		if err != nil {
			log.Error().Err(err).Msg("kafka consumer: unfarshal")
		}

		err = buyer.TryToBuyNFT(ctx, &event)
		if err != nil && !errors.Is(err, domain.ErrNoProfitableOffer) {
			log.Warn().Err(err).Msg("kafka consumer: buy NFT")
		}

		// Коммитим оффсет в consumer group
		err = c.reader.CommitMessages(ctx, m)
		if err != nil {
			log.Error().Err(err).Msg("kafka consumer: CommitMessages")
		}

		span.End() // Закрываем span
	}

	close(c.done)
}

func (c *Consumer) Close() {
	log.Info().Msg("kafka consumer: closing")

	c.stop()

	err := c.reader.Close()
	if err != nil {
		log.Error().Err(err).Msg("kafka consumer: reader.Close")
	}

	<-c.done

	log.Info().Msg("kafka consumer: closed")
}
