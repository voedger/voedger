/*
 * Copyright (c) 2025-present unTill Software Development Group B.V.
 * @author Michael Saigachenko
 */
package query2

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"slices"
	"strings"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/bus"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/istructsmem"
	"github.com/voedger/voedger/pkg/pipeline"
	"github.com/voedger/voedger/pkg/processors"
	"github.com/voedger/voedger/pkg/sys/collection"
)

type QueryParams struct {
	Constraints *Constraints
	Argument    map[string]interface{}
	RawArg      string
}

type Constraints struct {
	Order   []string
	Limit   int
	Skip    int
	Include []string
	Keys    []string
	Where   Where
}

type IQueryMessage interface {
	AppQName() appdef.AppQName
	WSID() istructs.WSID
	Responder() bus.IResponder
	RawParams() map[string]string
	DocID() istructs.IDType
	APIPath() processors.APIPath
	RequestCtx() context.Context
	QName() appdef.QName // e.g. Doc, View, Role
	PartitionID() istructs.PartitionID
	Host() string
	Token() string
	WorkspaceQName() appdef.QName // actually wsKind
	Accept() string
}

type apiPathHandler struct {
	isArrayResult   bool
	requestOpKind   appdef.OperationKind
	checkRateLimit  func(ctx context.Context, qw *queryWork) error
	setRequestType  func(ctx context.Context, qw *queryWork) error
	setResultType   func(ctx context.Context, qw *queryWork, statelessResources istructsmem.IStatelessResources) error
	authorizeResult func(ctx context.Context, qw *queryWork) error
	rowsProcessor   func(ctx context.Context, qw *queryWork) error
	exec            func(ctx context.Context, qw *queryWork) error
}

type SchemaMeta struct {
	SchemaTitle   string
	SchemaVersion string
	Description   string
	AppName       appdef.AppQName
}

type PublishedTypesFunc func(ws appdef.IWorkspace, role appdef.QName) iter.Seq2[appdef.IType,
	iter.Seq2[appdef.OperationKind, *[]appdef.FieldName]]

type ischema interface {
	appdef.IType
	appdef.IWithFields
}

type pathItem struct {
	Method  string
	Path    string
	APIPath processors.APIPath
}

type implIQueryMessage struct {
	appQName       appdef.AppQName
	wsid           istructs.WSID
	responder      bus.IResponder
	rawParams      map[string]string
	docID          istructs.IDType
	apiPath        processors.APIPath
	requestCtx     context.Context
	qName          appdef.QName
	partition      istructs.PartitionID
	host           string
	token          string
	workspaceQName appdef.QName
	headerAccept   string
}

var _ IQueryMessage = (*implIQueryMessage)(nil)

func (qm *implIQueryMessage) Accept() string {
	return qm.headerAccept
}
func (qm *implIQueryMessage) AppQName() appdef.AppQName {
	return qm.appQName
}
func (qm *implIQueryMessage) WSID() istructs.WSID {
	return qm.wsid
}
func (qm *implIQueryMessage) Responder() bus.IResponder {
	return qm.responder
}
func (qm *implIQueryMessage) RawParams() map[string]string {
	return qm.rawParams
}
func (qm *implIQueryMessage) DocID() istructs.IDType {
	return qm.docID
}
func (qm *implIQueryMessage) APIPath() processors.APIPath {
	return qm.apiPath
}
func (qm *implIQueryMessage) RequestCtx() context.Context {
	return qm.requestCtx
}
func (qm *implIQueryMessage) QName() appdef.QName {
	return qm.qName
}
func (qm *implIQueryMessage) PartitionID() istructs.PartitionID {
	return qm.partition
}
func (qm *implIQueryMessage) Host() string {
	return qm.host
}
func (qm *implIQueryMessage) Token() string {
	return qm.token
}
func (qm *implIQueryMessage) WorkspaceQName() appdef.QName {
	return qm.workspaceQName
}

type objectBackedByMap struct {
	istructs.IObject
	data map[string]interface{}
}

func (o objectBackedByMap) Release()                                { /* Do nothing*/ }
func (o objectBackedByMap) AsInt32(name appdef.FieldName) int32     { return o.data[name].(int32) }
func (o objectBackedByMap) AsInt64(name appdef.FieldName) int64     { return o.data[name].(int64) }
func (o objectBackedByMap) AsFloat32(name appdef.FieldName) float32 { return o.data[name].(float32) }
func (o objectBackedByMap) AsFloat64(name appdef.FieldName) float64 { return o.data[name].(float64) }
func (o objectBackedByMap) AsBytes(name appdef.FieldName) []byte    { return o.data[name].([]byte) }
func (o objectBackedByMap) AsString(name appdef.FieldName) string   { return o.data[name].(string) }
func (o objectBackedByMap) AsQName(name appdef.FieldName) appdef.QName {
	return o.data[name].(appdef.QName)
}
func (o objectBackedByMap) AsBool(name appdef.FieldName) bool { return o.data[name].(bool) }
func (o objectBackedByMap) AsRecordID(name appdef.FieldName) istructs.RecordID {
	return o.data[name].(istructs.RecordID)
}
func (o objectBackedByMap) SpecifiedValues(cb func(appdef.IField, interface{}) bool) {
	for fieldName, val := range o.data {
		if !cb(&coreutils.MockIField{FieldName: fieldName}, val) {
			return
		}
	}
}

type keys struct {
	pipeline.AsyncNOOP
	keys map[string]interface{}
}

func newKeys(paths []string) (o pipeline.IAsyncOperator) {
	k := &keys{keys: make(map[string]interface{})}

	var f func(keysMap map[string]interface{}, keys []string)
	f = func(keysMap map[string]interface{}, keys []string) {
		key := keys[0]
		if len(keys) == 1 {
			keysMap[key] = true
		} else {
			intf, ok := keysMap[key]
			if !ok {
				intf = make(map[string]interface{})
			}
			f(intf.(map[string]interface{}), keys[1:])
			keysMap[key] = intf
		}
	}
	for _, path := range paths {
		f(k.keys, splitPath(path))
	}
	return k
}

func (k *keys) DoAsync(_ context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	var f func(keysMap map[string]interface{}, data map[string]interface{})
	f = func(keysMap map[string]interface{}, data map[string]interface{}) {
		for key := range data {
			switch v1 := keysMap[key].(type) {
			case bool:
				// Do nothing
			case map[string]interface{}:
				switch v2 := data[key].(type) {
				case map[string]interface{}:
					f(v1, v2)
				case []map[string]interface{}:
					for i := range v2 {
						f(v1, v2[i])
					}
				}
			case nil:
				delete(data, key)
			}
		}
	}
	f(k.keys, work.(objectBackedByMap).data)
	return work, nil
}

type orderParam struct {
	field string
	asc   bool
}

type aggregator struct {
	pipeline.AsyncNOOP
	params      QueryParams
	orderParams []orderParam
	ww          []pipeline.IWorkpiece
}

func newAggregator(params QueryParams) pipeline.IAsyncOperator {
	a := &aggregator{
		params: params,
		ww:     make([]pipeline.IWorkpiece, 0),
	}
	for _, s := range params.Constraints.Order {
		if strings.HasPrefix(s, "-") {
			a.orderParams = append(a.orderParams, orderParam{field: strings.ReplaceAll(s, "-", ""), asc: false})
		} else {
			a.orderParams = append(a.orderParams, orderParam{field: s, asc: true})
		}
	}
	return a
}

func (a *aggregator) DoAsync(_ context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	a.ww = append(a.ww, work)
	return outWork, nil
}
func (a *aggregator) Flush(callback pipeline.OpFuncFlush) (err error) {
	err = a.order()
	if err != nil {
		return err
	}
	a.subList()
	for _, w := range a.ww {
		callback(w)
	}
	return nil
}
func (a *aggregator) order() (err error) {
	if len(a.orderParams) == 0 {
		return nil
	}
	slices.SortFunc(a.ww, func(wi, wj pipeline.IWorkpiece) int {
		for _, op := range a.orderParams {
			vi := wi.(objectBackedByMap).data[op.field]
			vj := wj.(objectBackedByMap).data[op.field]
			var c int
			switch typed := vi.(type) {
			case int32:
				c = compareOrdered(typed, vj.(int32), op.asc)
			case int64:
				c = compareOrdered(typed, vj.(int64), op.asc)
			case float32:
				c = compareOrdered(typed, vj.(float32), op.asc)
			case float64:
				c = compareOrdered(typed, vj.(float64), op.asc)
			case []byte:
				c = compareOrdered(string(typed), string(vj.([]byte)), op.asc)
			case string:
				c = compareOrdered(typed, vj.(string), op.asc)
			case appdef.QName:
				c = compareOrdered(typed.String(), vj.(appdef.QName).String(), op.asc)
			case bool:
				c = compareOrdered(boolToInt(typed), boolToInt(vj.(bool)), op.asc)
			case istructs.RecordID:
				c = compareOrdered(uint64(typed), uint64(vj.(istructs.RecordID)), op.asc)
			default:
				err = errors.New("unsupported type")
				continue
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})
	return err
}
func (a *aggregator) subList() {
	if a.params.Constraints.Limit == 0 && a.params.Constraints.Skip == 0 {
		return
	}
	if a.params.Constraints.Skip >= len(a.ww) {
		a.ww = []pipeline.IWorkpiece{}
		return
	}
	if a.params.Constraints.Skip+a.params.Constraints.Limit > len(a.ww) {
		a.ww = a.ww[a.params.Constraints.Skip:]
		return
	}
	a.ww = a.ww[a.params.Constraints.Skip : a.params.Constraints.Skip+a.params.Constraints.Limit]
}
func compareOrdered[T cmp.Ordered](v1, v2 T, asc bool) int {
	c := cmp.Compare(v1, v2)
	if asc {
		return c
	}
	return -c
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type sender struct {
	pipeline.AsyncNOOP
	responder          bus.IResponder
	rowsProcessorErrCh chan error
}

type arraySender struct {
	sender
	respWriter bus.IResponseWriter
}

type objectSender struct {
	sender
	contentType string
}

func (s *arraySender) DoAsync(_ context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	if s.respWriter == nil {
		s.respWriter = s.responder.StreamJSON(http.StatusOK)
	}
	return work, s.respWriter.Write(work.(objectBackedByMap).data)
}

func (s *objectSender) DoAsync(_ context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	return work, s.responder.Respond(bus.ResponseMeta{ContentType: s.contentType, StatusCode: http.StatusOK}, work.(objectBackedByMap).data)
}
func (s *sender) OnError(_ context.Context, err error) {
	s.rowsProcessorErrCh <- coreutils.WrapSysError(err, http.StatusBadRequest)
}

type filter struct {
	pipeline.AsyncNOOP
	Int32  map[string]map[int32]bool
	Int64  map[string]map[int64]bool
	String map[string]map[string]bool
}

func newFilter(qw *queryWork, fields []appdef.IField) (o pipeline.IAsyncOperator, err error) {
	f := &filter{
		Int32:  make(map[string]map[int32]bool),
		Int64:  make(map[string]map[int64]bool),
		String: make(map[string]map[string]bool),
	}
	if qw.queryParams.Constraints == nil || qw.queryParams.Constraints.Where == nil || len(qw.queryParams.Constraints.Where) == 0 {
		return nil, nil
	}
	where := qw.queryParams.Constraints.Where
	for _, field := range fields {
		switch field.DataKind() {
		case appdef.DataKind_int32:
			vv, err := getAsIntegers[int32](where, field.Name())
			if err != nil {
				return nil, err
			}
			addAllowedValues(f.Int32, field.Name(), vv)
		case appdef.DataKind_int64:
			vv, err := getAsIntegers[int64](where, field.Name())
			if err != nil {
				return nil, err
			}
			addAllowedValues(f.Int64, field.Name(), vv)
		case appdef.DataKind_string:
			vv, err := where.getAsString(field.Name())
			if err != nil {
				return nil, err
			}
			addAllowedValues(f.String, field.Name(), vv)
		default:
			// Do nothing
		}
	}
	if len(f.Int32) == 0 && len(f.Int64) == 0 && len(f.String) == 0 {
		return nil, nil
	}
	return f, nil
}

// addAllowedValues sets vv as the values that the filter allows for the field.
// A nil vv means that the field is absent from where and is not filtered; an empty vv allows no values
func addAllowedValues[T comparable](allowedValues map[string]map[T]bool, fieldName string, vv []T) {
	if vv == nil {
		return
	}
	values := make(map[T]bool, len(vv))
	for _, v := range vv {
		values[v] = true
	}
	allowedValues[fieldName] = values
}

func (f filter) DoAsync(_ context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	for fieldName, values := range f.Int32 {
		if !values[work.(istructs.IRowReader).AsInt32(fieldName)] {
			return nil, nil
		}
	}
	for fieldName, values := range f.Int64 {
		if !values[work.(istructs.IRowReader).AsInt64(fieldName)] {
			return nil, nil
		}
	}
	for fieldName, values := range f.String {
		if !values[work.(istructs.IRowReader).AsString(fieldName)] {
			return nil, nil
		}
	}
	return work, nil
}

type Where map[string]interface{}

// getAsIntegers returns the values of the integer field k from where: one value, the values of $in, or nil if k is absent.
// An empty $in gives an empty, non-nil list, which matches no rows
func getAsIntegers[T int32 | int64](w Where, k string) (vv []T, err error) {
	switch v := w[k].(type) {
	case json.Number:
		val, err := coreutils.ClarifyJSONNumber[T](v)
		if err != nil {
			return nil, err
		}
		return []T{val}, nil
	case map[string]interface{}:
		in, ok := v["$in"]
		if !ok {
			return nil, errUnsupportedConstraint
		}
		params, ok := in.([]interface{})
		if !ok {
			return nil, errUnexpectedParams
		}
		vv = make([]T, 0, len(params))
		for _, param := range params {
			number, ok := param.(json.Number)
			if !ok {
				return nil, errUnsupportedType
			}
			val, err := coreutils.ClarifyJSONNumber[T](number)
			if err != nil {
				return nil, err
			}
			vv = append(vv, val)
		}
		return vv, nil
	case nil:
		return nil, nil
	default:
		return nil, errUnsupportedType
	}
}
func (w Where) getAsString(k string) (vv []string, err error) {
	switch v := w[k].(type) {
	case string:
		vv = append(vv, v)
	case map[string]interface{}:
		in, ok := v["$in"]
		if !ok {
			return nil, errUnsupportedConstraint
		}
		params, ok := in.([]interface{})
		if !ok {
			return nil, errUnexpectedParams
		}
		vv = make([]string, 0, len(params)) // an empty $in matches no rows, so it must not look like an absent field
		for _, param := range params {
			vv = append(vv, param.(string))
		}
	case nil:
	default:
		err = errUnsupportedType
	}
	return vv, err
}

type queryResultWrapper struct {
	istructs.IObject
	qName appdef.QName
}

func (w queryResultWrapper) AsQName(name appdef.FieldName) appdef.QName {
	if name == appdef.SystemField_QName {
		return w.qName
	}
	return w.IObject.AsQName(name)
}

type include struct {
	pipeline.AsyncNOOP
	refFieldsAndContainers [][]string
	wsid                   istructs.WSID
	ad                     appdef.IAppDef
	records                istructs.IRecords
	viewRecords            istructs.IViewRecords
	cdoc                   bool
	events                 istructs.IEvents
}

func newInclude(qw *queryWork, cdoc bool) (o pipeline.IAsyncOperator) {
	i := &include{
		refFieldsAndContainers: make([][]string, 0),
		wsid:                   qw.msg.WSID(),
		ad:                     qw.appStructs.AppDef(),
		records:                qw.appStructs.Records(),
		viewRecords:            qw.appStructs.ViewRecords(),
		cdoc:                   cdoc,
		events:                 qw.appStructs.Events(),
	}
	for _, s := range qw.queryParams.Constraints.Include {
		i.refFieldsAndContainers = append(i.refFieldsAndContainers, strings.Split(s, "."))
	}
	return i
}

func (i include) DoAsync(ctx context.Context, work pipeline.IWorkpiece) (outWork pipeline.IWorkpiece, err error) {
	relations, err := i.getRelations(ctx, work)
	if err != nil {
		return nil, err
	}
	for _, refFieldsAndContainers := range i.refFieldsAndContainers {
		err = i.fill(work.(objectBackedByMap).data, refFieldsAndContainers, relations, refFieldsAndContainers)
		if err != nil {
			return nil, err
		}
	}
	return work, nil
}
func (i include) recordToMap(id istructs.RecordID) (obj map[string]interface{}, err error) {
	record, err := i.records.Get(i.wsid, true, id)
	if err != nil {
		return nil, err
	}
	if record.AsQName(appdef.SystemField_QName) != appdef.NullQName {
		return coreutils.FieldsToMap(record, i.ad), nil
	}
	record, err = i.events.GetORec(i.wsid, id, istructs.NullOffset)
	if err != nil {
		return nil, err
	}
	return coreutils.FieldsToMap(record, i.ad), nil
}
func (i include) fill(parent map[string]interface{}, refFieldsAndContainers []string, relations map[istructs.RecordID]map[string][]istructs.RecordID, refFieldOrContainerExpression []string) (err error) {
	if len(refFieldsAndContainers) == 0 {
		return nil
	}

	err = i.checkField(parent, refFieldsAndContainers[0], refFieldOrContainerExpression)
	if err != nil {
		return err
	}

	if id, ok := parent[appdef.SystemField_ID].(istructs.RecordID); ok {
		for container, ids := range relations[id] {
			if container != refFieldsAndContainers[0] {
				continue
			}
			_, hasChildren := parent[container]
			if hasChildren {
				continue
			}
			parent[container] = ids
		}
	}

	switch v := parent[refFieldsAndContainers[0]].(type) {
	case istructs.RecordID:
		child, e := i.recordToMap(v)
		if e != nil {
			return e
		}
		parent[refFieldsAndContainers[0]] = child
		e = i.fill(child, refFieldsAndContainers[1:], relations, refFieldOrContainerExpression)
		if e != nil {
			return e
		}
	case map[string]interface{}:
		e := i.fill(v, refFieldsAndContainers[1:], relations, refFieldOrContainerExpression)
		if e != nil {
			return e
		}
	case []istructs.RecordID:
		items := make([]map[string]interface{}, 0)
		for _, id := range v {
			item, e := i.recordToMap(id)
			if e != nil {
				return e
			}
			e = i.fill(item, refFieldsAndContainers[1:], relations, refFieldOrContainerExpression)
			if e != nil {
				return e
			}
			items = append(items, item)
		}
		parent[refFieldsAndContainers[0]] = items
	case []map[string]interface{}:
		items := make([]map[string]interface{}, 0)
		for _, item := range v {
			err = i.fill(item, refFieldsAndContainers[1:], relations, refFieldOrContainerExpression)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		parent[refFieldsAndContainers[0]] = items
	case nil:
		// Do nothing
	default:
		return errUnsupportedType
	}
	return nil
}
func (i include) getRelations(ctx context.Context, work pipeline.IWorkpiece) (relations map[istructs.RecordID]map[string][]istructs.RecordID, err error) {
	relations = make(map[istructs.RecordID]map[string][]istructs.RecordID)
	if !i.cdoc {
		return relations, nil
	}
	kbCollectionView := i.viewRecords.KeyBuilder(collection.QNameCollectionView)
	kbCollectionView.PutInt32(collection.Field_PartKey, collection.PartitionKeyCollection)
	kbCollectionView.PutQName(collection.Field_DocQName, work.(objectBackedByMap).data[appdef.SystemField_QName].(appdef.QName))
	kbCollectionView.PutRecordID(collection.Field_DocID, work.(objectBackedByMap).data[appdef.SystemField_ID].(istructs.RecordID))
	err = i.viewRecords.Read(ctx, i.wsid, kbCollectionView, func(_ istructs.IKey, value istructs.IValue) (err error) {
		record := value.AsRecord(collection.Field_Record)
		if record.AsRecordID(appdef.SystemField_ParentID) == istructs.NullRecordID {
			return nil
		}

		containers, okContainers := relations[record.AsRecordID(appdef.SystemField_ParentID)]
		if !okContainers {
			containers = make(map[string][]istructs.RecordID)
		}
		container, okContainer := containers[record.AsString(appdef.SystemField_Container)]
		if !okContainer {
			container = make([]istructs.RecordID, 0)
		}
		container = append(container, record.ID())

		containers[record.AsString(appdef.SystemField_Container)] = container
		relations[record.AsRecordID(appdef.SystemField_ParentID)] = containers
		return nil
	})
	return relations, err
}
func (i include) checkField(parent map[string]interface{}, refFieldOrContainer string, refFieldOrContainerExpression []string) (err error) {
	iType := i.ad.Type(parent[appdef.SystemField_QName].(appdef.QName))
	if withFields, ok := iType.(appdef.IWithFields); ok {
		for _, field := range withFields.RefFields() {
			if field.Name() == refFieldOrContainer {
				return nil
			}
		}
	}
	if withContainers, ok := iType.(appdef.IWithContainers); ok {
		for _, field := range withContainers.Containers() {
			if field.Name() == refFieldOrContainer {
				return nil
			}
		}
	}
	return fmt.Errorf("field expression - '%s', '%s' - %w", strings.Join(refFieldOrContainerExpression, "."), refFieldOrContainer, errUnexpectedField)
}
