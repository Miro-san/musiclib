package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// CLIError is the unified error structure emitted on stderr when --json is set
// (see docs/PRODUCT.md §6.2).
type CLIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func writeCLIError(stderr io.Writer, asJSON bool, code, message, hint string, exitCode int) int {
	if asJSON {
		_ = writeJSON(stderr, struct {
			Error CLIError `json:"error"`
		}{Error: CLIError{Code: code, Message: message, Hint: hint}})
		return exitCode
	}
	if hint != "" {
		fmt.Fprintf(stderr, "错误 [%s]: %s\n提示: %s\n", code, message, hint)
	} else {
		fmt.Fprintf(stderr, "错误 [%s]: %s\n", code, message)
	}
	return exitCode
}

// mapLedgerError translates domain and storage errors to stable codes, hints,
// and process exit codes.
//
// Exit code mapping:
//   - 2 (ExitUsage): invalid input / malformed arguments / barcode as external ID
//   - 3 (ExitNeedsReview): duplicate copy needs --another-copy, or already confirmed
//   - 4 (ExitValidation): not found / conflict / idempotency conflict / target exists
//   - 5 (ExitRuntime): IO / database runtime errors
func mapLedgerError(stderr io.Writer, asJSON bool, err error) int {
	switch {
	case errors.Is(err, core.ErrAdditionalCopyRequired):
		return writeCLIError(stderr, asJSON, "ADDITIONAL_COPY_REQUIRED", err.Error(), "如确认要再登记一份独立收藏，请加上 --another-copy", ExitNeedsReview)
	case errors.Is(err, core.ErrNoExistingCopyForAdditional):
		return writeCLIError(stderr, asJSON, "NO_EXISTING_COPY", err.Error(), "首次登记请去掉 --another-copy", ExitNeedsReview)
	case errors.Is(err, core.ErrReleaseAlreadyConfirmed):
		return writeCLIError(stderr, asJSON, "RELEASE_ALREADY_CONFIRMED", err.Error(), "该发行版本已确认，无需重复确认", ExitNeedsReview)
	case errors.Is(err, core.ErrItemAlreadyRevoked):
		return writeCLIError(stderr, asJSON, "ITEM_ALREADY_REVOKED", err.Error(), "该收藏项已撤销，不可重复撤销或修改", ExitNeedsReview)
	case errors.Is(err, core.ErrBarcodeNotExternalID):
		return writeCLIError(stderr, asJSON, "INVALID_EXTERNAL_PROVIDER", err.Error(), "条码请作为 release 的 --barcode 证据字段填写", ExitUsage)
	case errors.Is(err, core.ErrInvalidInput):
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "检查参数取值后重试", ExitUsage)
	case errors.Is(err, storage.ErrIdempotencyConflict):
		return writeCLIError(stderr, asJSON, "IDEMPOTENCY_CONFLICT", err.Error(), "同一 --idempotency-key 不得用于不同请求内容", ExitValidation)
	case errors.Is(err, core.ErrConflict):
		return writeCLIError(stderr, asJSON, "CONFLICT", err.Error(), "目标记录已存在冲突，未做覆盖", ExitValidation)
	case errors.Is(err, core.ErrNotFound):
		return writeCLIError(stderr, asJSON, "NOT_FOUND", err.Error(), "请检查 ID 是否正确", ExitValidation)
	case errors.Is(err, storage.ErrBackupTargetExists), errors.Is(err, storage.ErrRestoreTargetExists):
		return writeCLIError(stderr, asJSON, "TARGET_EXISTS", err.Error(), "拒绝覆盖已有文件，请指定新的路径", ExitValidation)
	case errors.Is(err, storage.ErrBackupFileMissing):
		return writeCLIError(stderr, asJSON, "BACKUP_MISSING", err.Error(), "请确认 --backup 文件路径存在", ExitValidation)
	case errors.Is(err, storage.ErrSchemaUpgradeRequired):
		return writeCLIError(stderr, asJSON, "SCHEMA_UPGRADE_REQUIRED", err.Error(), "先执行 musiclib init --db <库> --with-backup", ExitValidation)
	case errors.Is(err, storage.ErrSchemaTooNew), errors.Is(err, storage.ErrSchemaTooOld), errors.Is(err, storage.ErrMigrationChecksumMismatch), errors.Is(err, storage.ErrMigrationHistoryCorrupt):
		return writeCLIError(stderr, asJSON, "SCHEMA_INCOMPATIBLE", err.Error(), "请核对程序版本与数据库 schema_version", ExitValidation)
	default:
		return writeCLIError(stderr, asJSON, "RUNTIME_ERROR", err.Error(), "", ExitRuntime)
	}
}
