import {
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  UseGuards,
} from '@nestjs/common';
import {arr, bool, obj, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {PiBody} from '../common/decorators/pi-schema.decorator.js';
import {RequestAbortSignal} from '../common/decorators/request-abort-signal.decorator.js';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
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
    @PiBody(runCompatRequestSchema, {
      message: '请输入 1 至 4096 个字符的 prompt',
    })
    body: Static<typeof runCompatRequestSchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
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
      signal,
    );
    return {
      text: outcome.text,
      conversationId: outcome.conversationId,
      turns: outcome.turns,
      ...(outcome.usage ? {usage: outcome.usage} : {}),
    };
  }
}
