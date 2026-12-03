package sls

import (
	"encoding/json"
	fmt "fmt"

	"github.com/gogo/protobuf/proto"
)

func ParseProtobufList(data []byte) ([]*LogGroup, error) {
	if len(data) == 0 {
		return nil, nil
	}

	logGroupList := &LogGroupList{}
	if err := proto.Unmarshal(data, logGroupList); err == nil && len(logGroupList.LogGroups) > 0 {
		return logGroupList.LogGroups, nil
	}

	return nil, fmt.Errorf("cannot parse proto data: no LogGroup or LogGroupList")
}

func ProcessPullLogsResponse(bodyBytes []byte) ([]byte, error) {
	logGroups, err := ParseProtobufList(bodyBytes)
	if err != nil {
		return nil, fmt.Errorf("parse proto object failed: %v", err)
	}
	logGroupList := &LogGroupList{
		LogGroups: logGroups,
	}

	jsonData, err := json.Marshal(logGroupList)
	if err != nil {
		return nil, fmt.Errorf("serilization failed: %v", err)
	}

	return jsonData, nil
}
