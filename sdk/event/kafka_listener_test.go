package event

import (
	"testing"

	"github.com/IBM/sarama"
	"github.com/stretchr/testify/require"
)

func TestParseKafkaVersion(t *testing.T) {
	t.Run("the default version is accepted by Kafka 4 brokers", func(t *testing.T) {
		// Kafka 4 dropped the protocol versions older than 2.1 (KIP-896): a
		// client without a configured version must not fall below it.
		v, err := ParseKafkaVersion("")
		require.NoError(t, err)
		require.True(t, v.IsAtLeast(sarama.V2_1_0_0), "default version %s is rejected by Kafka 4", v)
	})

	t.Run("a configured version wins over the default", func(t *testing.T) {
		v, err := ParseKafkaVersion("2.1.1")
		require.NoError(t, err)
		require.Equal(t, sarama.V2_1_1_0, v)
	})

	t.Run("an invalid version is an error", func(t *testing.T) {
		_, err := ParseKafkaVersion("not-a-version")
		require.Error(t, err)
	})
}
