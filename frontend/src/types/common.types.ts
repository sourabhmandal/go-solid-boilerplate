import { z } from "zod";

export const errorDetailsSchema = z.object({
  statusCode: z.number().optional(),
  code: z.string().optional(),
  message: z.string().optional(),
  details: z.string().optional(),
  error: z.string().optional(),
});
export type ErrorDetails = z.infer<typeof errorDetailsSchema>;

export const apiSuccessResponseSchema = z.object({
  success: z.boolean(),
  message: z.string().optional(),
});
export type ApiSuccessResponse = z.infer<typeof apiSuccessResponseSchema>;
