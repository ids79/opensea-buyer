package domain

type KafkaEvent struct {
	Topic string
	Key   []byte
	Value []byte
}
