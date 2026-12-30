/*
 * Copyright (c) 2021-present Sigma-Soft, Ltd.
 * @author: Nikolay Nikitin
 */

package istructsmem

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"

	"github.com/untillpro/dynobuffers"

	"github.com/voedger/voedger/pkg/appdef"
	"github.com/voedger/voedger/pkg/coreutils"
	"github.com/voedger/voedger/pkg/istructs"
	"github.com/voedger/voedger/pkg/istructsmem/internal/containers"
	"github.com/voedger/voedger/pkg/istructsmem/internal/utils"
)

// Converts specified value to the value according to data kind
// number types must be the same as DataKind, e.g. DataKind_int32 -> int32 is expected only
// float64 value is accepted in case of DataKind_float64 only
// If value type is not corresponding to kind then next conversions are available:
//
//	— json.Number can be converted to all numeric kinds (int32, int64, float32, float64, RecordID)
//	  — overflowing is checked
//	— string value can be converted to QName and []byte kinds
//
// QName values, record- and event- values returned as []byte
func (row *rowType) clarifyJSONValue(value any, kind appdef.DataKind) (res any, err error) {
	switch kind {
	case appdef.DataKind_int8: // #3435 [~server.vsql.smallints/cmp.istructs~impl]
		return clarifyJSONNumber[int8](value, kind)
	case appdef.DataKind_int16: // #3435 [~server.vsql.smallints/cmp.istructs~impl]
		return clarifyJSONNumber[int16](value, kind)
	case appdef.DataKind_int32:
		return clarifyJSONNumber[int32](value, kind)
	case appdef.DataKind_int64:
		return clarifyJSONNumber[int64](value, kind)
	case appdef.DataKind_float32:
		return clarifyJSONNumber[float32](value, kind)
	case appdef.DataKind_float64:
		return clarifyJSONNumber[float64](value, kind)
	case appdef.DataKind_RecordID:
		if v, ok := value.(int64); ok {
			if v < 0 {
				return nil, ErrWrongRecordID("negative value %d", v)
			}
			return istructs.RecordID(v), nil
		}
		return clarifyJSONNumber[istructs.RecordID](value, kind)
	case appdef.DataKind_bytes:
		switch v := value.(type) {
		case string:
			bytes, err := base64.StdEncoding.DecodeString(v)
			if err != nil {
				return nil, err
			}
			return bytes, nil
		case []byte:
			return v, nil
		}
	case appdef.DataKind_string:
		if v, ok := value.(string); ok {
			return v, nil
		}
	case appdef.DataKind_QName:
		switch v := value.(type) {
		case string:
			qName, err := appdef.ParseQName(v)
			if err != nil {
				return nil, err
			}
			id, err := row.appCfg.qNames.ID(qName)
			if err != nil {
				return nil, err
			}
			b := make([]byte, 2)
			binary.BigEndian.PutUint16(b, id)
			return b, nil
		case appdef.QName:
			id, err := row.appCfg.qNames.ID(v)
			if err != nil {
				return nil, err
			}
			b := make([]byte, 2)
			binary.BigEndian.PutUint16(b, id)
			return b, nil
		}
	case appdef.DataKind_bool:
		if v, ok := value.(bool); ok {
			return v, nil
		}
	case appdef.DataKind_Record:
		if v, ok := value.(*recordType); ok {
			return v.storeToBytes(), nil
		}
	case appdef.DataKind_Event:
		if v, ok := value.(*eventType); ok {
			return v.storeToBytes(), nil
		}
	}
	return nil, ErrWrongFieldType("value has type «%T», but «%s» expected", value, kind.TrimString())
}

func clarifyJSONNumber[T interface{ number | istructs.RecordID }](value any, kind appdef.DataKind) (any, error) {
	switch v := value.(type) {
	case T:
		return v, nil
	case json.Number:
		return coreutils.ClarifyJSONNumber[T](v)
	}
	return nil, ErrWrongFieldType("value has type «%T», but «%s» expected", value, kind.TrimString())
}

func dynoBufGetWord(dyB *dynobuffers.Buffer, fieldName appdef.FieldName) (value uint16, ok bool) {
	if b := dyB.GetByteArray(fieldName); b != nil {
		if bytes := b.Bytes(); len(bytes) == 2 {
			value = binary.BigEndian.Uint16(bytes)
			return value, true
		}
	}
	return 0, false
}

// Returns a copy of dynobuffer data with all modifications applied. Dynobuffer is not changed
func encodeUserFields(dyB *dynobuffers.Buffer) ([]byte, error) {
	b, err := dyB.ToBytes()
	if err != nil {
		return nil, err
	}
	return utils.CopyBytes(b), nil
}

func storeRow(row *rowType, buf *bytes.Buffer) {
	var userFields []byte
	if row.QName() != appdef.NullQName {
		var err error
		if userFields, err = row.dyB.ToBytes(); err != nil {
			// no test
			panic(enrichError(err, row))
		}
	}
	storeRowFields(row, userFields, buf)
}

// Stores row type, row system fields and specified encoded user fields. Row dynobuffer is not used
func storeRowFields(row *rowType, userFields []byte, buf *bytes.Buffer) {
	id, err := row.QNameID()
	if err != nil {
		// no test
		panic(enrichError(err, row))
	}
	utils.WriteUint16(buf, id)
	if row.QName() == appdef.NullQName {
		return
	}

	storeRowSysFields(row, buf)

	length := uint32(len(userFields)) // nolint G115 considering int32 is enough to store the event
	utils.WriteUint32(buf, length)
	utils.SafeWriteBuf(buf, userFields)
}

func storeRowSysFields(row *rowType, buf *bytes.Buffer) {
	sysFieldMask := uint16(0)
	if row.ID() != istructs.NullRecordID {
		sysFieldMask |= sfm_ID
	}
	if row.parentID != istructs.NullRecordID {
		sysFieldMask |= sfm_ParentID
	}
	if row.container != "" {
		sysFieldMask |= sfm_Container
	}
	if !row.isActive {
		sysFieldMask |= sfm_IsActive
	}

	utils.WriteUint16(buf, sysFieldMask)

	if row.ID() != istructs.NullRecordID {
		utils.WriteUint64(buf, uint64(row.ID()))
	}
	if row.parentID != istructs.NullRecordID {
		utils.WriteUint64(buf, uint64(row.parentID))
	}
	if row.container != "" {
		id, err := row.containerID()
		if err != nil {
			// no test
			panic(enrichError(err, row))
		}
		utils.WriteUint16(buf, uint16(id))
	}
	if !row.isActive {
		utils.WriteBool(buf, false)
	}
}

func loadRow(row *rowType, codecVer byte, buf *bytes.Buffer) (err error) {
	row.clear()

	var qNameID uint16
	if qNameID, err = utils.ReadUInt16(buf); err != nil {
		return enrichError(err, "error read row QNameID")
	}
	if err := row.setQNameID(qNameID); err != nil {
		return err
	}
	if row.QName() == appdef.NullQName {
		return nil
	}

	if err := loadRowSysFields(row, codecVer, buf); err != nil {
		return err
	}

	length := uint32(0)
	if length, err = utils.ReadUInt32(buf); err != nil {
		return enrichError(err, "error read dynobuffer length")
	}
	if buf.Len() < int(length) {
		return enrichError(io.ErrUnexpectedEOF, "error read dynobuffer, expected %d bytes, but only %d bytes is available", length, buf.Len())
	}
	row.resetUserFields(buf.Next(int(length)))

	return nil
}

// Returns system fields mask combination for type kind, see sfm_××× consts
func typeKindSysFieldsMask(kind appdef.TypeKind) uint16 {
	sfm := uint16(0)
	if exists, _ := kind.HasSystemField(appdef.SystemField_ID); exists {
		sfm |= sfm_ID
	}
	if exists, _ := kind.HasSystemField(appdef.SystemField_ParentID); exists {
		sfm |= sfm_ParentID
	}
	if exists, _ := kind.HasSystemField(appdef.SystemField_Container); exists {
		sfm |= sfm_Container
	}
	if exists, _ := kind.HasSystemField(appdef.SystemField_IsActive); exists {
		sfm |= sfm_IsActive
	}
	return sfm
}

func loadRowSysFields(row *rowType, codecVer byte, buf *bytes.Buffer) (err error) {
	var sysFieldMask uint16

	if codecVer == codec_RawDynoBuffer {
		sysFieldMask = typeKindSysFieldsMask(row.typ.Kind())
	} else {
		if sysFieldMask, err = utils.ReadUInt16(buf); err != nil {
			return enrichError(err, "error read system fields mask")
		}
	}

	if (sysFieldMask & sfm_ID) == sfm_ID {
		var id uint64
		if id, err = utils.ReadUInt64(buf); err != nil {
			return enrichError(err, "error read record ID")
		}
		row.setID(istructs.RecordID(id))
	}
	if (sysFieldMask & sfm_ParentID) == sfm_ParentID {
		var id uint64
		if id, err = utils.ReadUInt64(buf); err != nil {
			return enrichError(err, "error read parent record ID")
		}
		row.setParent(istructs.RecordID(id))
	}
	if (sysFieldMask & sfm_Container) == sfm_Container {
		var id uint16
		if id, err = utils.ReadUInt16(buf); err != nil {
			return enrichError(err, "error read record container ID")
		}
		if err := row.setContainerID(containers.ContainerID(id)); err != nil {
			return enrichError(err, "error read record container")
		}
	}
	if (sysFieldMask & sfm_IsActive) == sfm_IsActive {
		var a bool
		if a, err = utils.ReadBool(buf); err != nil {
			return enrichError(err, "error read record is active")
		}
		row.setActive(a)
	}
	return nil
}
