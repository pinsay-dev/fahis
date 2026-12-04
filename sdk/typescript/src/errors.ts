export type ErrorOutcome = "not_started" | "failed" | "unknown";

export type FahisErrorInit = {
  code: string;
  message: string;
  retryable?: boolean;
  outcome?: ErrorOutcome;
  completedCount?: number;
  failedIndex?: number;
  snapshotId?: string;
};

/** An error envelope from the fahis server, or a failure of the driver (process, protocol, timeout). */
export class FahisError extends Error {
  readonly code: string;
  readonly retryable: boolean;
  readonly outcome: ErrorOutcome;
  readonly completedCount?: number;
  readonly failedIndex?: number;
  readonly snapshotId?: string;

  constructor(init: FahisErrorInit) {
    super(init.message);
    this.name = "FahisError";
    this.code = init.code;
    this.retryable = init.retryable ?? false;
    this.outcome = init.outcome ?? "unknown";
    if (init.completedCount !== undefined) this.completedCount = init.completedCount;
    if (init.failedIndex !== undefined) this.failedIndex = init.failedIndex;
    if (init.snapshotId !== undefined) this.snapshotId = init.snapshotId;
  }
}

export function driverError(message: string, stderrTail?: string): FahisError {
  const tail = stderrTail && stderrTail.length > 0 ? `\nfahis stderr: ${stderrTail}` : "";
  return new FahisError({ code: "DRIVER_ERROR", message: message + tail, retryable: false, outcome: "unknown" });
}
