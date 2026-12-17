package groups

import (
	"math"
	"strings"
	"testing"

	"github.com/multiversx/mx-chain-core-go/data/transaction"
	"github.com/stretchr/testify/require"
)

const normalAuthentication = `{"formatVersion":1,"policyVersion":"1","schemeID":2,"publicKey":"ab","operation":1}`
const updateAuthentication = `{"formatVersion":1,"policyVersion":"0","schemeID":1,"publicKey":"ab","operation":2,` +
	`"requestedSchemeID":2,"requestedPublicKey":"cd","possessionSignature":"ef"}`

func decodeTransactionJSON(body string) (transaction.FrontendTransaction, error) {
	return decodeTransaction(strings.NewReader(body))
}

func TestDecodeTransactionAuthentication(t *testing.T) {
	t.Parallel()

	const prefix = `{"signature":"aa","authentication":`
	for _, tc := range []struct {
		name  string
		input string
		want  *transaction.AccountAuthentication
	}{
		{"legacy", `{"signature":"aa"}`, nil},
		{"normal", prefix + normalAuthentication + "}", &transaction.AccountAuthentication{
			FormatVersion: 1, PolicyVersion: 1, SchemeID: 2, PublicKey: []byte{0xab}, Operation: 1,
		}},
		{"registration", prefix + updateAuthentication + "}", &transaction.AccountAuthentication{
			FormatVersion: 1, SchemeID: 1, PublicKey: []byte{0xab}, Operation: 2,
			RequestedSchemeID: 2, RequestedPublicKey: []byte{0xcd}, PossessionSignature: []byte{0xef},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := decodeTransactionJSON(tc.input)
			require.NoError(t, err)
			require.Equal(t, "aa", tx.Signature)
			auth, err := decodeAuthenticationBytes(tx.Authentication)
			require.NoError(t, err)
			require.Equal(t, tc.want, auth)
		})
	}
	tx, err := decodeTransactionJSON(prefix + strings.Replace(normalAuthentication, `"1"`, `"18446744073709551615"`, 1) + "}")
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), tx.Authentication.PolicyVersion)
}

func TestRejectInvalidAuthenticationJSON(t *testing.T) {
	t.Parallel()

	edit := func(from, to string) string { return strings.Replace(normalAuthentication, from, to, 1) }
	for _, input := range []string{
		"null", "[]", "{}", "42", `"text"`,
		edit(`"1"`, "null"), edit(`"1"`, "1"), edit(`"1"`, `"01"`), edit(`"1"`, `"-1"`),
		edit(`"1"`, `"18446744073709551616"`), edit(`"policyVersion":"1",`, ""),
		edit(`"operation":1`, `"operation":2`), edit(`"operation":1`, `"operation":0`),
		edit(`"schemeID":2`, `"schemeID":4294967296`), edit(`"publicKey":"ab"`, `"publicKey":null`),
		edit(`"schemeID":2`, `"schemeID":2,"schemeID":3`),
		edit("}", `,"requestedSchemeID":0}`), edit("}", `,"signature":"aa"}`),
		edit("}", `,"unknown":true}`), normalAuthentication + `,"authentication":null`,
		normalAuthentication + `,"authentication":` + updateAuthentication,
		strings.Replace(updateAuthentication, `,"possessionSignature":"ef"`, "", 1),
	} {
		body := `{"authentication":` + input + "}"
		_, err := decodeTransactionJSON(body)
		require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication, body)
		batch, err := decodeSendMultipleTransactions(strings.NewReader("[{},"+body+"]"), 2)
		require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication, body)
		require.Nil(t, batch)
	}
}

func TestAuthenticationFieldRejectsTruncatedObject(t *testing.T) {
	t.Parallel()

	for _, input := range []string{`{"key`, `{"formatVersion":1`} {
		var field authenticationField
		require.ErrorIs(t, field.UnmarshalJSON([]byte(input)), transaction.ErrInvalidAccountAuthentication)
		require.Nil(t, field.value)
	}
}

func TestDecodeAuthenticationByteLimits(t *testing.T) {
	t.Parallel()

	key := strings.Repeat("ab", transaction.MaxAccountAuthenticationKeyBytes)
	signature := strings.Repeat("cd", transaction.MaxAccountAuthenticationSignatureBytes)
	input := transaction.FrontendAccountAuthentication{
		PublicKey: key, RequestedPublicKey: key, PossessionSignature: signature,
	}
	auth, err := decodeAuthenticationBytes(&input)
	require.NoError(t, err)
	require.Len(t, auth.PublicKey, transaction.MaxAccountAuthenticationKeyBytes)
	require.Len(t, auth.RequestedPublicKey, transaction.MaxAccountAuthenticationKeyBytes)
	require.Len(t, auth.PossessionSignature, transaction.MaxAccountAuthenticationSignatureBytes)

	for _, field := range []*string{&input.PublicKey, &input.RequestedPublicKey, &input.PossessionSignature} {
		original := *field
		for _, invalid := range []string{"a", "zz", original + "aa"} {
			*field = invalid
			result, err := decodeAuthenticationBytes(&input)
			require.ErrorIs(t, err, transaction.ErrInvalidAccountAuthentication)
			require.Nil(t, result)
		}
		*field = original
	}
}

func FuzzTransactionAuthentication(f *testing.F) {
	for _, envelope := range []string{normalAuthentication, updateAuthentication, "null", "{}"} {
		f.Add(envelope)
	}
	f.Fuzz(func(t *testing.T, envelope string) {
		tx, err := decodeTransactionJSON(`{"authentication":` + envelope + "}")
		if err != nil {
			return
		}
		require.NotNil(t, tx.Authentication)
		auth, err := decodeAuthenticationBytes(tx.Authentication)
		if err == nil {
			require.NotEmpty(t, auth.PublicKey)
			require.LessOrEqual(t, len(auth.PublicKey), transaction.MaxAccountAuthenticationKeyBytes)
		}
	})
}

func BenchmarkDecodeTransactionAuthentication(b *testing.B) {
	for name, body := range map[string]string{
		"legacy": `{"signature":"aa"}`,
		"normal": `{"authentication":` + normalAuthentication + "}",
		"max_update": `{"authentication":` + strings.NewReplacer(
			"ab", strings.Repeat("ab", transaction.MaxAccountAuthenticationKeyBytes),
			"cd", strings.Repeat("cd", transaction.MaxAccountAuthenticationKeyBytes),
			"ef", strings.Repeat("ef", transaction.MaxAccountAuthenticationSignatureBytes),
		).Replace(updateAuthentication) + "}",
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tx, err := decodeTransactionJSON(body)
				if err != nil {
					b.Fatal(err)
				}
				if _, err = decodeAuthenticationBytes(tx.Authentication); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
