package telemetry

import (
	"errors"
	"testing"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/stretchr/testify/require"
)

type codedSuiteError struct {
	code string
	err  error
}

func (e *codedSuiteError) Error() string          { return e.err.Error() }
func (e *codedSuiteError) Unwrap() error          { return e.err }
func (e *codedSuiteError) LocalErrorCode() string { return e.code }

func TestProfileAndCredentialLocalErrorClassification(t *testing.T) {
	userFaultCodes := []string{
		LocalErrorConfigReadFailed,
		LocalErrorConfigParseFailed,
		LocalErrorProfileNotFound,
		LocalErrorProfileNotConfigured,
		LocalErrorAuthModeInvalid,
		LocalErrorAuthFieldMissing,
		LocalErrorAuthFieldInvalid,
	}
	for _, code := range userFaultCodes {
		err := &codedSuiteError{code: code, err: errors.New("boom")}
		require.Equal(t, "UserFault", classifyResult(err, nil), code)

		event, buildErr := BuildEvent(BuildInput{Err: err})
		require.NoError(t, buildErr)
		require.Equal(t, "UserFault", event.Result, code)
		require.Equal(t, code, event.LocalErrorCode, code)
		require.Empty(t, event.APIErrorCode, code)
		require.Zero(t, event.HTTPStatusCode, code)
	}

	fetchErr := &codedSuiteError{code: LocalErrorCredentialFetchFailed, err: errors.New("provider down")}
	require.Equal(t, "Failure", classifyResult(fetchErr, nil), "provider failure is not a user fault")

	event, err := BuildEvent(BuildInput{Err: fetchErr})
	require.NoError(t, err)
	require.Equal(t, "Failure", event.Result)
	require.Equal(t, LocalErrorCredentialFetchFailed, event.LocalErrorCode)
}

func TestCredentialFetchFailureDoesNotLeakAPIDetails(t *testing.T) {
	teaErr := &tea.SDKError{
		Code:       tea.String("InvalidAccessKeyId.NotFound"),
		Message:    tea.String("provider rejected the credential"),
		StatusCode: tea.Int(404),
	}
	fetchErr := &codedSuiteError{code: LocalErrorCredentialFetchFailed, err: teaErr}

	event, err := BuildEvent(BuildInput{Err: fetchErr})
	require.NoError(t, err)
	require.Equal(t, LocalErrorCredentialFetchFailed, event.LocalErrorCode)
	require.Equal(t, "Failure", event.Result)
	require.Empty(t, event.APIErrorCode, "provider failure must not surface as an API error code")
	require.Zero(t, event.HTTPStatusCode, "provider failure must not surface an API http status")

	// A genuine business API error (no provider reason code) still reports its
	// real code and status.
	businessEvent, bizErr := BuildEvent(BuildInput{Err: teaErr})
	require.NoError(t, bizErr)
	require.Equal(t, "InvalidAccessKeyId.NotFound", businessEvent.APIErrorCode)
	require.Equal(t, 404, businessEvent.HTTPStatusCode)
	require.Empty(t, businessEvent.LocalErrorCode)
}
