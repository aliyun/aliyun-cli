package sls

import (
	"encoding/json"
	"testing"

	"github.com/gogo/protobuf/proto"
	"github.com/stretchr/testify/assert"
)

func TestParseProtobufList(t *testing.T) {
	t.Run("EmptyData", func(t *testing.T) {
		result, err := ParseProtobufList([]byte{})
		assert.NoError(t, err)
		assert.Nil(t, result)
	})

	t.Run("ValidLogGroupList", func(t *testing.T) {
		// Create a sample LogGroup
		logGroup := &LogGroup{
			Logs: []*Log{{
				Time: proto.Uint32(1234567890),
			}},
			Topic: proto.String("test-topic"),
		}

		// Create a LogGroupList with the LogGroup
		logGroupList := &LogGroupList{
			LogGroups: []*LogGroup{logGroup},
		}

		// Marshal to protobuf bytes
		data, err := proto.Marshal(logGroupList)
		assert.NoError(t, err)

		// Test parsing
		result, err := ParseProtobufList(data)
		assert.NoError(t, err)
		assert.NotNil(t, result)
		assert.Len(t, result, 1)
		assert.Equal(t, "test-topic", *result[0].Topic)
	})

	t.Run("TimeNsFixed32WireFormat", func(t *testing.T) {
		log := &Log{
			Time:   proto.Uint32(1712345678),
			TimeNs: proto.Uint32(999),
			Contents: []*LogContent{
				{Key: proto.String("k"), Value: proto.String("v")},
			},
		}
		logBytes, err := proto.Marshal(log)
		assert.NoError(t, err)
		// Field 4 (TimeNs) with wireType 5 (fixed32): tag = (4<<3)|5 = 0x25,
		// followed by little-endian uint32(999) = 0xe7, 0x03, 0x00, 0x00.
		assert.Contains(t, string(logBytes), string([]byte{0x25, 0xe7, 0x03, 0x00, 0x00}))

		listBytes, err := proto.Marshal(&LogGroupList{
			LogGroups: []*LogGroup{{Logs: []*Log{log}}},
		})
		assert.NoError(t, err)

		parsed, err := ParseProtobufList(listBytes)
		assert.NoError(t, err)
		if assert.Len(t, parsed, 1) && assert.Len(t, parsed[0].Logs, 1) {
			assert.Equal(t, uint32(999), parsed[0].Logs[0].GetTimeNs())
			assert.Empty(t, parsed[0].Logs[0].XXX_unrecognized)
		}

		jsonOut, err := ProcessPullLogsResponse(listBytes)
		assert.NoError(t, err)
		assert.Contains(t, string(jsonOut), `"TimeNs":999`)
	})

	t.Run("InvalidData", func(t *testing.T) {
		invalidData := []byte("invalid protobuf data")
		result, err := ParseProtobufList(invalidData)
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "cannot parse proto data")
	})
}

func TestProcessPullLogsResponse(t *testing.T) {
	t.Run("ValidLogGroups", func(t *testing.T) {
		// Create sample LogGroups
		logGroups := []*LogGroup{
			{
				Logs: []*Log{{
					Time: proto.Uint32(1234567890),
				}},
				Topic: proto.String("test-topic"),
			},
		}

		// Create LogGroupList and marshal to bytes
		logGroupList := &LogGroupList{LogGroups: logGroups}
		bodyBytes, err := proto.Marshal(logGroupList)
		assert.NoError(t, err)

		// Test processing
		result, err := ProcessPullLogsResponse(bodyBytes)
		assert.NoError(t, err)
		assert.NotNil(t, result)

		// Verify the result is valid JSON
		var parsedResult LogGroupList
		err = json.Unmarshal(result, &parsedResult)
		assert.NoError(t, err)
		assert.Len(t, parsedResult.LogGroups, 1)
		assert.Equal(t, "test-topic", *parsedResult.LogGroups[0].Topic)
	})

	t.Run("InvalidData", func(t *testing.T) {
		invalidData := []byte("invalid data")
		result, err := ProcessPullLogsResponse(invalidData)
		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "parse proto object failed")
	})
}
