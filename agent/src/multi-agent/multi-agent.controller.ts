import {
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  UseGuards,
} from '@nestjs/common';
import {arr, bool, int, obj, oneOf, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {PiBody} from '../common/decorators/pi-schema.decorator.js';
import {RequestAbortSignal} from '../common/decorators/request-abort-signal.decorator.js';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {MultiAgentService} from './multi-agent.service.js';

const multiAgentRequestSchema = obj({
  mode: opt(oneOf(['delegated', 'research_verify'])),
  prompt: str({minLength: 1, maxLength: 8192}),
  subQuestions: opt(arr(str({minLength: 1, maxLength: 2048}), {maxItems: 8})),
  requireVerification: opt(bool()),
  maxTurns: opt(int({minimum: 1, maximum: 16})),
  timeoutMs: opt(int({minimum: 1000, maximum: 300_000})),
});

@Controller('internal/multi-agent')
@UseGuards(ServiceTokenGuard)
export class MultiAgentController {
  constructor(private readonly multiAgent: MultiAgentService) {}

  @Post('runs')
  @HttpCode(HttpStatus.OK)
  run(
    @PiBody(multiAgentRequestSchema)
    body: Static<typeof multiAgentRequestSchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.multiAgent.run(
      {
        mode: body.mode ?? 'research_verify',
        prompt: body.prompt.trim(),
        ...(body.subQuestions ? {subQuestions: body.subQuestions} : {}),
        ...(body.requireVerification !== undefined
          ? {requireVerification: body.requireVerification}
          : {}),
        ...(body.maxTurns !== undefined ? {maxTurns: body.maxTurns} : {}),
        ...(body.timeoutMs !== undefined ? {timeoutMs: body.timeoutMs} : {}),
      },
      signal,
    );
  }
}
