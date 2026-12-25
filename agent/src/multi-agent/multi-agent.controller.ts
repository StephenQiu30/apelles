import {
  Body,
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  Res,
  UseGuards,
} from '@nestjs/common';
import {arr, bool, int, obj, oneOf, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {FastifyReply} from 'fastify';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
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
  async run(
    @Body(new PiSchemaValidationPipe(multiAgentRequestSchema))
    body: Static<typeof multiAgentRequestSchema>,
    @Res({passthrough: true}) reply: FastifyReply,
  ) {
    const disconnected = new AbortController();
    const onClose = () => disconnected.abort();
    reply.raw.once('close', onClose);
    if (reply.raw.destroyed) {
      disconnected.abort();
    }
    try {
      return await this.multiAgent.run(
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
        disconnected.signal,
      );
    } finally {
      reply.raw.off('close', onClose);
    }
  }
}
