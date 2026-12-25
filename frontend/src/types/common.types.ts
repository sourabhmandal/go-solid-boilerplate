export interface ErrorDetails {
  statusCode?: number;
  code?: string;
  message?: string;
  details?: string;
  error?: string;
}

export interface ApiSuccessResponse {
  success: boolean;
  message?: string;
}
