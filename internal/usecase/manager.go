package usecase

type Manager struct {
	postgres Postgres
	redis    Redis
	kafka    Kafka
}

func NewManager(postgres Postgres, redis Redis, kafka Kafka) *Manager {
	return &Manager{
		postgres: postgres,
		redis:    redis,
		kafka:    kafka,
	}
}
