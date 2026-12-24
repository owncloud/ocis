package store

import (
	"context"
	"errors"
	"testing"

	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"
	"github.com/owncloud/ocis/v2/services/settings/pkg/settings"
	"github.com/stretchr/testify/require"
)

var valueScenarios = []struct {
	name  string
	value *settingsmsg.Value
}{
	{
		name: "generic-test-with-system-resource",
		value: &settingsmsg.Value{
			Id:          value1,
			BundleId:    bundle1,
			SettingId:   setting1,
			AccountUuid: accountUUID1,
			Resource: &settingsmsg.Resource{
				Type: settingsmsg.Resource_TYPE_SYSTEM,
			},
			Value: &settingsmsg.Value_StringValue{
				StringValue: "lalala",
			},
		},
	},
	{
		name: "generic-test-with-file-resource",
		value: &settingsmsg.Value{
			Id:          value2,
			BundleId:    bundle2,
			SettingId:   setting2,
			AccountUuid: accountUUID1,
			Resource: &settingsmsg.Resource{
				Type: settingsmsg.Resource_TYPE_FILE,
				Id:   "adfba82d-919a-41c3-9cd1-5a3f83b2bf76",
			},
			Value: &settingsmsg.Value_StringValue{
				StringValue: "tralala",
			},
		},
	},
	{
		name: "value without accountUUID",
		value: &settingsmsg.Value{
			Id:          value3,
			BundleId:    bundle3,
			SettingId:   setting2,
			AccountUuid: "",
			Resource: &settingsmsg.Resource{
				Type: settingsmsg.Resource_TYPE_FILE,
				Id:   "adfba82d-919a-41c3-9cd1-5a3f83b2bf76",
			},
			Value: &settingsmsg.Value_StringValue{
				StringValue: "tralala",
			},
		},
	},
}

func TestValues(t *testing.T) {
	for i := range valueScenarios {
		index := i
		t.Run(valueScenarios[index].name, func(t *testing.T) {
			s := initStore()
			setupRoles(s)
			value := valueScenarios[index].value
			v, err := s.WriteValue(value)
			require.NoError(t, err)
			require.Equal(t, value, v)

			v, err = s.ReadValue(value.Id)
			require.NoError(t, err)
			require.Equal(t, value, v)
		})
	}
}

func TestListValues(t *testing.T) {
	s := initStore()
	setupRoles(s)
	for _, v := range valueScenarios {
		_, err := s.WriteValue(v.value)
		require.NoError(t, err)
	}

	// empty accountid returns only values with empty accountud
	vs, err := s.ListValues("", "")
	require.NoError(t, err)
	require.Len(t, vs, 1)

	// filled accountid returns matching and empty accountUUID values
	vs, err = s.ListValues("", accountUUID1)
	require.NoError(t, err)
	require.Len(t, vs, 3)

	// filled bundleid only returns matching values
	vs, err = s.ListValues(bundle3, accountUUID1)
	require.NoError(t, err)
	require.Len(t, vs, 1)

}

// A value file that cannot be decoded must not hide the other values. The
// scan reads the files in an undefined order, so run it several times.
func TestReadValueByUniqueIdentifiersSkipsBrokenFile(t *testing.T) {
	s := initStore()
	setupRoles(s)
	want := valueScenarios[0].value
	_, err := s.WriteValue(want)
	require.NoError(t, err)
	require.NoError(t, s.mdc.SimpleUpload(context.Background(), valuePath("0b3d6f84-0000-4000-8000-000000000001"), []byte("{not json")))

	for i := 0; i < 20; i++ {
		v, err := s.ReadValueByUniqueIdentifiers(want.AccountUuid, want.SettingId)
		require.NoError(t, err, "run %d", i)
		require.Equal(t, want.Id, v.Id)
	}
}

// With no match, a broken file means that the answer is unknown. The store
// must not answer ErrNotFound, because a caller then uses its default value.
func TestReadValueByUniqueIdentifiersBrokenFileWithoutMatchIsAnError(t *testing.T) {
	s := initStore()
	setupRoles(s)
	require.NoError(t, s.mdc.SimpleUpload(context.Background(), valuePath("0b3d6f84-0000-4000-8000-000000000001"), []byte("{not json")))

	_, err := s.ReadValueByUniqueIdentifiers(accountUUID1, setting1)
	require.Error(t, err)
	require.False(t, errors.Is(err, settings.ErrNotFound))
}

func TestReadValueByUniqueIdentifiersWithoutMatchIsNotFound(t *testing.T) {
	s := initStore()
	setupRoles(s)
	_, err := s.WriteValue(valueScenarios[0].value)
	require.NoError(t, err)

	_, err = s.ReadValueByUniqueIdentifiers(accountUUID1, "11111111-2222-4333-8444-555555555555")
	require.ErrorIs(t, err, settings.ErrNotFound)
}
