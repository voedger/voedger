/*
 * Copyright (c) 2023-present unTill Pro, Ltd.
 *
 * @author Daniil Solovyov
 */

package query2

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/appparts"
	"github.com/voedger/voedger/pkg/bus"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/goutils/logger"
	"github.com/voedger/voedger/pkg/goutils/testingu"
	"github.com/voedger/voedger/pkg/iprocbus"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/metrics"
	"github.com/voedger/voedger/pkg/processors"
	"github.com/voedger/voedger/pkg/state"
)

type undeliverableErrorReply struct{ bus.IResponder }

func (undeliverableErrorReply) Respond(bus.ResponseMeta, any) error {
	return bus.ErrSendResponseTimeout
}

func TestQueryErrorsLogParameters(t *testing.T) {
	require := require.New(t)
	// An undeployed app fails before parameters are parsed on both login paths.
	parts, cleanup, err := appparts.New2(t.Context(), nil, nil, appparts.NullActualizerRunner, appparts.NullSchedulerRunner, nil, nil)
	require.NoError(err)
	t.Cleanup(cleanup)
	channel := make(iprocbus.ServiceChannel)
	service := ProvideServiceFactory()(channel, parts, 1, imetrics.Provide(), "vvm", nil, nil, nil, nil, nil, state.StateOpts{}, nil)
	var wg sync.WaitGroup
	wg.Go(func() { service.Run(t.Context()) })
	t.Cleanup(wg.Wait)

	t.Run("processing and delivery errors both include parameters", func(t *testing.T) {
		logs := logger.StartCapture(t, logger.LogLevelError)
		channel <- NewIQueryMessage(t.Context(), istructs.AppQName_test1_app1, 1, undeliverableErrorReply{},
			map[string]string{"keys": "Name"}, 0, processors.APIPaths_Schema, appdef.NullQName, 0, "", "", appdef.NullQName, "")

		const params = "params: map[keys:Name]"
		logs.EventuallyHasLine("level=ERROR", "stage=qp.error", `msg="failed to send error: timeout sending response, `, params)
		logs.HasLine("level=ERROR", "stage=qp.error", `msg="application test1/app1 not found: not found, `, params)
	})

	registry := istructs.AppQName_sys_registry
	tokenQuery := appdef.NewQName("registry", "IssuePrincipalToken")
	const loginArgs = `{"login": "public-reader", "password": "test-password-5355"}`
	const tokenArgs = `{"Login": "registry-reader", "Password": "test-password-5355"}`
	for _, tc := range []struct {
		name  string
		app   appdef.AppQName
		path  processors.APIPath
		qName appdef.QName
		args  string
	}{
		{"login arguments are logged as received", istructs.AppQName_test1_app1, processors.APIPath_Auth_Login, appdef.NullQName, loginArgs},
		{"forwarded arguments are logged as received", registry, processors.APIPath_Queries, tokenQuery, tokenArgs},
		{"malformed login arguments are logged as received", istructs.AppQName_test1_app1, processors.APIPath_Auth_Login, appdef.NullQName, strings.TrimSuffix(loginArgs, "}")},
		{"malformed forwarded arguments are logged as received", registry, processors.APIPath_Queries, tokenQuery, strings.TrimSuffix(tokenArgs, "}")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := logger.StartCapture(t, logger.LogLevelError)
			params := map[string]string{"args": tc.args}
			sender := bus.NewIRequestSender(testingu.MockTime, func(ctx context.Context, _ bus.Request, responder bus.IResponder) {
				channel <- NewIQueryMessage(ctx, tc.app, 1, responder, params, 0, tc.path, tc.qName, 0, "", "", appdef.NullQName, "")
			})
			rows, _, _, err := sender.SendRequest(t.Context(), bus.Request{})
			require.NoError(err)
			for range rows {
			}
			expected := "application " + tc.app.String() + " not found: not found, params: map[args:" + tc.args + "]"
			logs.HasLine("level=ERROR", "stage=qp.error", "msg="+strconv.Quote(expected))
		})
	}
}

func Test_getCombinations(t *testing.T) {
	t.Run("1x1", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{{1}})

		require.Equal(t, [][]interface{}{{1}}, combinations)
	})
	t.Run("1x2", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{{1, 2}})

		require.Equal(t, [][]interface{}{{1}, {2}}, combinations)
	})
	t.Run("2x2", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{1, 2},
			{"a", "b"},
		})

		require.Equal(t, [][]interface{}{
			{1, "a"},
			{1, "b"},
			{2, "a"},
			{2, "b"},
		}, combinations)
	})
	t.Run("1x2x3", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{"a"},
			{true, false},
			{1, 2, 3},
		})

		require.Equal(t, [][]interface{}{
			{"a", true, 1},
			{"a", true, 2},
			{"a", true, 3},
			{"a", false, 1},
			{"a", false, 2},
			{"a", false, 3},
		}, combinations)
	})
	t.Run("1x3x2", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{"a"},
			{1, 2, 3},
			{true, false},
		})

		require.Equal(t, [][]interface{}{
			{"a", 1, true},
			{"a", 1, false},
			{"a", 2, true},
			{"a", 2, false},
			{"a", 3, true},
			{"a", 3, false},
		}, combinations)
	})
	t.Run("2x1x3", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{true, false},
			{"a"},
			{1, 2, 3},
		})

		require.Equal(t, [][]interface{}{
			{true, "a", 1},
			{true, "a", 2},
			{true, "a", 3},
			{false, "a", 1},
			{false, "a", 2},
			{false, "a", 3},
		}, combinations)
	})
	t.Run("2х3х1", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{true, false},
			{1, 2, 3},
			{"a"},
		})

		require.Equal(t, [][]interface{}{
			{true, 1, "a"},
			{true, 2, "a"},
			{true, 3, "a"},
			{false, 1, "a"},
			{false, 2, "a"},
			{false, 3, "a"},
		}, combinations)
	})
	t.Run("3x1x2", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{1, 2, 3},
			{"a"},
			{true, false},
		})

		require.Equal(t, [][]interface{}{
			{1, "a", true},
			{1, "a", false},
			{2, "a", true},
			{2, "a", false},
			{3, "a", true},
			{3, "a", false},
		}, combinations)
	})
	t.Run("3x2x1", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{1, 2, 3},
			{true, false},
			{"a"},
		})

		require.Equal(t, [][]interface{}{
			{1, true, "a"},
			{1, false, "a"},
			{2, true, "a"},
			{2, false, "a"},
			{3, true, "a"},
			{3, false, "a"},
		}, combinations)
	})
	t.Run("3x2x4", func(t *testing.T) {
		combinations := getCombinations([][]interface{}{
			{2021, 2022, 2023},
			{time.January, time.April},
			{10, 12, 17, 23},
		})

		require.Equal(t, [][]interface{}{
			{2021, time.January, 10},
			{2021, time.January, 12},
			{2021, time.January, 17},
			{2021, time.January, 23},
			{2021, time.April, 10},
			{2021, time.April, 12},
			{2021, time.April, 17},
			{2021, time.April, 23},
			{2022, time.January, 10},
			{2022, time.January, 12},
			{2022, time.January, 17},
			{2022, time.January, 23},
			{2022, time.April, 10},
			{2022, time.April, 12},
			{2022, time.April, 17},
			{2022, time.April, 23},
			{2023, time.January, 10},
			{2023, time.January, 12},
			{2023, time.January, 17},
			{2023, time.January, 23},
			{2023, time.April, 10},
			{2023, time.April, 12},
			{2023, time.April, 17},
			{2023, time.April, 23},
		}, combinations)
	})
}

// whereIntegersCase is a where value of one field and the expected result of parsing it as T
type whereIntegersCase[T int32 | int64] struct {
	name     string
	value    any // nil means that the field is absent from where
	expected []T
	err      error
}

func checkWhereIntegers[T int32 | int64](t *testing.T, cases []whereIntegersCase[T]) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require := require.New(t)
			where := Where{}
			if c.value != nil {
				where["Fld"] = c.value
			}

			actual, err := getAsIntegers[T](where, "Fld")

			if c.err != nil {
				require.ErrorIs(err, c.err)
				return
			}
			require.NoError(err)
			require.Equal(c.expected, actual)
		})
	}
}

// whereIn returns the where value of the $in constraint with the given elements, as the where parameter decodes it:
// a non-nil list even when there are no elements
func whereIn(elements ...any) map[string]any {
	return map[string]any{"$in": append([]any{}, elements...)}
}

func Test_getAsIntegers(t *testing.T) {
	// values are typed as the where parameter decodes them: json.Number, map[string]any and []any
	t.Run("int64", func(t *testing.T) {
		checkWhereIntegers(t, []whereIntegersCase[int64]{
			{name: "single number gives one value", value: json.Number("42"), expected: []int64{42}},
			{name: "$in list gives all its values", value: whereIn(json.Number("1"), json.Number("2")), expected: []int64{1, 2}},
			{name: "absent field gives nil, which means no constraint"},
			{name: "empty $in list gives an empty list, which matches no rows", value: whereIn(), expected: []int64{}},
			{name: "value above the int32 range is accepted", value: json.Number("140737488486399"), expected: []int64{140737488486399}},
			{name: "value above the int64 range is rejected", value: json.Number("9223372036854775808"), err: strconv.ErrRange},
			{name: "non-number value is rejected", value: "42", err: errUnsupportedType},
			{name: "non-number $in element is rejected", value: whereIn(json.Number("1"), "2"), err: errUnsupportedType},
		})
	})
	t.Run("int32", func(t *testing.T) {
		checkWhereIntegers(t, []whereIntegersCase[int32]{
			{name: "single number gives one value", value: json.Number("42"), expected: []int32{42}},
			{name: "$in list gives all its values", value: whereIn(json.Number("1"), json.Number("2")), expected: []int32{1, 2}},
			{name: "value above the int32 range is rejected", value: json.Number("140737488486399"), err: coreutils.ErrNumberOverflow},
		})
	})
}

func Test_getAsString_EmptyInGivesEmptyList(t *testing.T) {
	require := require.New(t)

	actual, err := Where{"Fld": whereIn()}.getAsString("Fld")

	// an empty list, not nil, so that the filter and the read key match no rows instead of ignoring the field
	require.NoError(err)
	require.Equal([]string{}, actual)
}

func Test_splitPath(t *testing.T) {
	tests := []struct {
		path string
		want []string
	}{
		{path: `name`, want: []string{"name"}},
		{path: `obj.name`, want: []string{"obj", "name"}},
		{path: `"foo.bar".baz`, want: []string{"foo.bar", "baz"}},
		{path: `part1."inner.part".part2`, want: []string{"part1", "inner.part", "part2"}},
		{path: `a."b.c.d".e.f`, want: []string{"a", "b.c.d", "e", "f"}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s to %s", tt.path, tt.want), func(t *testing.T) {
			require.Equal(t, tt.want, splitPath(tt.path))
		})
	}
}
