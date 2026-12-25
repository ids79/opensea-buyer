package kafka_producer

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/segmentio/kafka-go"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/metrics"
)

type Config struct {
	Addr        []string `envconfig:"KAFKA_WRITER_ADDR"  required:"true"`
	UseProducer bool     `envconfig:"KAFKA_USE_PRODUCER"`
}

type Producer struct {
	writer      *kafka.Writer
	metrics     *metrics.Process
	UseProducer bool
}

func New(c Config, m *metrics.Process) *Producer {
	w := &kafka.Writer{
		Addr:         kafka.TCP(c.Addr...),
		RequiredAcks: kafka.RequireAll,
		ErrorLogger:  logger.ErrorLogger(),
		Async:        true,
	}

	return &Producer{
		writer:      w,
		metrics:     m,
		UseProducer: c.UseProducer,
	}
}

func (p *Producer) UseProducerEnabled() bool {
	return p.UseProducer
}

func (p *Producer) Produce(ctx context.Context, events ...domain.KafkaEvent) error {
	const produce = "produce"
	defer p.metrics.Duration(produce, time.Now())

	msgs := make([]kafka.Message, 0, len(events))

	for _, e := range events {
		msg := kafka.Message{
			Topic: e.Topic,
			Key:   e.Key,
			Value: e.Value,
		}
		msgs = append(msgs, msg)
	}

	err := p.writer.WriteMessages(ctx, msgs...)
	if err != nil {
		p.metrics.Total(produce, metrics.Error)

		return fmt.Errorf("p.writer.WriteMessages: %w", err)
	}

	p.metrics.Total(produce, metrics.Ok)

	return nil
}

func (p *Producer) Close() {
	err := p.writer.Close()
	if err != nil {
		log.Error().Err(err).Msg("kafka producer: p.writer.Close")
	}

	log.Info().Msg("kafka producer: closed")
}
