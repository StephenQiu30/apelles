import {compile, int, lit, obj, str, union} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {StepDispatch} from './step.schema.js';

const claimResponseSchema = union([
  obj({status: lit('settled')}),
  obj({
    status: lit('execute'),
    token: str({minLength: 1, maxLength: 128}),
    prompt: str({minLength: 1}),
    leaseMs: int({minimum: 1}),
  }),
]);

const claimResponseValidator = compile(claimResponseSchema);

export type ClaimResponse = Static<typeof claimResponseSchema>;

export type StepReceipt =
  | {status: 'succeeded'; result: string}
  | {status: 'failed'; failure: 'timeout' | 'model_failed'};

export class TaskApiError extends Error {
  constructor(
    readonly statusCode: number,
    readonly path: string,
  ) {
    super(`Go task API returned HTTP ${String(statusCode)} for ${path}`);
    this.name = 'TaskApiError';
  }
}

export class TaskApi {
  constructor(
    private readonly origin: URL,
    private readonly token: string,
  ) {}

  async claim(step: StepDispatch, signal: AbortSignal): Promise<ClaimResponse> {
    const response = await this.post(
      '/internal/agent/steps/claim',
      step,
      signal,
    );
    const parsed = claimResponseValidator.validate(await response.json());
    if (!parsed.ok) {
      throw new Error('Go task claim response is invalid');
    }
    return parsed.value;
  }

  async complete(
    step: StepDispatch,
    token: string,
    receipt: StepReceipt,
    signal: AbortSignal,
  ): Promise<void> {
    const path =
      '/internal/agent/tasks/' +
      encodeURIComponent(step.runId) +
      '/steps/' +
      encodeURIComponent(step.stepId) +
      '/receipt';
    await this.post(path, {...receipt, token}, signal);
  }

  private async post(path: string, body: object, signal: AbortSignal) {
    const response = await fetch(new URL(path, this.origin), {
      method: 'POST',
      redirect: 'error',
      headers: {
        authorization: 'Bearer ' + this.token,
        'content-type': 'application/json',
      },
      body: JSON.stringify(body),
      signal: AbortSignal.any([signal, AbortSignal.timeout(5000)]),
    });
    if (!response.ok) {
      await response.body?.cancel();
      throw new TaskApiError(response.status, path);
    }
    return response;
  }
}
