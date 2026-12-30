/*
 * Copyright (c) 2024-present unTill Pro, Ltd.
 * @author Alisher Nurmanov
 */

package amazondb

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/smithy-go/middleware"
	"github.com/stretchr/testify/require"

	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/goutils/testingu"
	"github.com/voedger/voedger/pkg/istorage"
)

func TestBasicUsage(t *testing.T) {
	if !coreutils.IsDynamoDBStorage() {
		t.Skip()
	}
	asf := Provide(DefaultDynamoDBParams, testingu.MockTime)
	istorage.TechnologyCompatibilityKit(t, asf)
}

// A read after a successful write finds the write only if it is a strongly consistent read.
// DynamoDB Local reads are always consistent, so a test that writes and then reads cannot show this:
// the test checks the requests that the driver sends
func TestTTLReadsAreConsistent(t *testing.T) {
	pKey := []byte("pKey")
	cCols := []byte("cCols")
	tests := []struct {
		method string
		read   func(storage istorage.IAppStorage) error
	}{
		{
			method: "TTLGet",
			read: func(storage istorage.IAppStorage) error {
				data := make([]byte, 0)
				_, err := storage.TTLGet(pKey, cCols, &data)
				return err
			},
		},
		{
			method: "QueryTTL",
			read: func(storage istorage.IAppStorage) error {
				_, _, err := storage.QueryTTL(pKey, cCols)
				return err
			},
		},
		{
			method: "TTLRead",
			read: func(storage istorage.IAppStorage) error {
				return storage.TTLRead(context.Background(), pKey, nil, nil, func([]byte, []byte) error { return nil })
			},
		},
	}

	for _, test := range tests {
		t.Run(test.method+" reads with ConsistentRead", func(t *testing.T) {
			require := require.New(t)
			recorder := &requestRecorder{}
			storage := &implIAppStorage{
				client: dynamodb.New(dynamodb.Options{
					Region:     DefaultDynamoDBParams.Region,
					APIOptions: []func(*middleware.Stack) error{recorder.addTo},
				}),
				keySpace: dynamoDBTableName("test"),
				iTime:    testingu.MockTime,
			}

			require.NoError(test.read(storage))

			require.Len(recorder.inputs, 1)
			require.True(consistentReadOf(recorder.inputs[0]), "ConsistentRead of %T", recorder.inputs[0])
		})
	}
}

// requestRecorder is a DynamoDB client middleware that records the input of each request
// and returns an empty result instead of sending the request
type requestRecorder struct {
	inputs []any
}

func (r *requestRecorder) addTo(stack *middleware.Stack) error {
	return stack.Initialize.Add(middleware.InitializeMiddlewareFunc("recordRequest",
		func(_ context.Context, in middleware.InitializeInput, _ middleware.InitializeHandler) (middleware.InitializeOutput, middleware.Metadata, error) {
			r.inputs = append(r.inputs, in.Parameters)
			switch in.Parameters.(type) {
			case *dynamodb.GetItemInput:
				return middleware.InitializeOutput{Result: &dynamodb.GetItemOutput{}}, middleware.Metadata{}, nil
			case *dynamodb.QueryInput:
				return middleware.InitializeOutput{Result: &dynamodb.QueryOutput{}}, middleware.Metadata{}, nil
			default:
				return middleware.InitializeOutput{}, middleware.Metadata{}, fmt.Errorf("unexpected request %T", in.Parameters)
			}
		}), middleware.Before)
}

func consistentReadOf(input any) bool {
	switch input := input.(type) {
	case *dynamodb.GetItemInput:
		return aws.ToBool(input.ConsistentRead)
	case *dynamodb.QueryInput:
		return aws.ToBool(input.ConsistentRead)
	default:
		return false
	}
}
