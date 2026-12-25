import {
  Body,
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  Res,
  UseGuards,
} from '@nestjs/common';
import {arr, bool, obj, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {FastifyReply} from 'fastify';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {ConversationsService} from './conversations.service.js';

const sourceRefSchema = obj({
  sourceId: str({minLength: 1, maxLength: 128}),
  versionId: str({maxLength: 128}),
});

const runCompatRequestSchema = obj({
  prompt: str({minLength: 1, maxLength: 4096}),
  sessionId: opt(str({minLength: 1, maxLength: 128})),
  workspaceId: opt(str({minLength: 1, maxLength: 128})),
  userId: opt(str({minLength: 1, maxLength: 64})),
  requestId: opt(str({minLength: 1, maxLength: 128})),
  enableMemory: opt(bool()),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
});

/** Backward-compatible synchronous `/internal/runs` endpoint backed by Pi Durable. */
@Controller('internal/runs')
@UseGuards(ServiceTokenGuard)
export class RunsCompatController {
  constructor(private readonly conversations: ConversationsService) {}

  @Post()
  @HttpCode(HttpStatus.OK)
  async run(
    @Body(
      new PiSchemaValidationPipe(runCompatRequestSchema, {
        message: '请输入 1 至 4096 个字符的 prompt',
      }),
    )
    body: Static<typeof runCompatRequestSchema>,
    @Res({passthrough: true}) reply: FastifyReply,
  ) {
    const disconnected = new AbortController();
    const onClose = () => disconnected.abort();
    reply.raw.once('close', onClose);
    if (reply.raw.destroyed) {
      disconnected.abort();
    }
    try {
      const outcome = await this.conversations.runSync(
        {
          prompt: body.prompt.trim(),
          ...(body.sessionId ? {sessionId: body.sessionId} : {}),
          ...(body.workspaceId ? {workspaceId: body.workspaceId} : {}),
          ...(body.userId ? {userId: body.userId} : {}),
          ...(body.requestId ? {requestId: body.requestId} : {}),
          ...(body.enableMemory !== undefined
            ? {enableMemory: body.enableMemory}
            : {}),
          ...(body.revokedSourceRefs
            ? {revokedSourceRefs: body.revokedSourceRefs}
            : {}),
        },
        disconnected.signal,
      );
      return {
        text: outcome.text,
        conversationId: outcome.conversationId,
        turns: outcome.turns,
      };
    } finally {
      reply.raw.off('close', onClose);
    }
  }
}
