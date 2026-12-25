import type { ErrorDetails } from "@/types";

export class AppError extends Error {
  toDisplay: boolean;
  code: string;
  statusCode: number;
  details?: string;

  constructor(message: string) {
    super(message);
    this.name = "APP_ERROR";
    this.toDisplay = true;
    this.code = "UNKNOWN_ERROR";
    this.statusCode = 500;
    this.details = undefined;
  }
}

export class ToastableError extends AppError {
  constructor(statusCode: number, json: Partial<ErrorDetails>) {
    super(json.message ?? json.error ?? "An error occurred");
    this.name = "TOAST_ERROR";
    this.statusCode = statusCode;
    this.code = json.code ?? "UNKNOWN_ERROR";
    this.details = json.details;
  }
}
