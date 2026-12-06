package app

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/config"
)

func TestNewLoggerHonoursLevelAndFormat(t *testing.T) {
	var text bytes.Buffer
	logger, err := NewLogger(config.Log{Level: "warn", Format: config.LogText}, &text)
	require.NoError(t, err)
	logger.Info("quiet")
	logger.Warn("loud", "panel", "7.3")
	require.NotContains(t, text.String(), "quiet")
	require.Contains(t, text.String(), "level=WARN")
	require.Contains(t, text.String(), "msg=loud")
	require.Contains(t, text.String(), "panel=7.3")

	var structured bytes.Buffer
	logger, err = NewLogger(config.Log{Level: "debug", Format: config.LogJSON}, &structured)
	require.NoError(t, err)
	logger.Debug("detail", "attempt", 2)
	var record map[string]any
	require.NoError(t, json.Unmarshal(structured.Bytes(), &record))
	require.Equal(t, "DEBUG", record["level"])
	require.Equal(t, "detail", record["msg"])
	require.EqualValues(t, 2, record["attempt"])
}

func TestNewLoggerRejectsAnUnknownLevel(t *testing.T) {
	_, err := NewLogger(config.Log{Level: "loud", Format: config.LogText}, &bytes.Buffer{})
	require.ErrorContains(t, err, "loud")
}
