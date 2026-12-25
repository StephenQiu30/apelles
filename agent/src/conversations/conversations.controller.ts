import {
  BadRequestException,
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Param,
  ParseIntPipe,
  Post,
  Query,
  Sse,
  UseGuards,
} from '@nestjs/common';
import type {MessageEvent} from '@nestjs/common';
import {
  arr,
  bool,
  int,
  obj,
  oneOf,
  opt,
  str,
  unknown as unknownSchema,
} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {Observable} from 'rxjs';
import {PiBody} from '../common/decorators/pi-schema.decorator.js';
import {RequestAbortSignal} from '../common/decorators/request-abort-signal.decorator.js';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {ConversationsService} from './conversations.service.js';

const sourceRefSchema = obj({
  sourceId: str({minLength: 1, maxLength: 128}),
  versionId: str({maxLength: 128}),
});

const ensureConversationSchema = obj({
  workspaceId: opt(str({minLength: 1, maxLength: 128})),
  userId: opt(str({minLength: 1, maxLength: 64})),
  sessionKey: opt(str({minLength: 1, maxLength: 128})),
  role: opt(str({minLength: 1, maxLength: 64})),
  model: opt(
    obj({
      provider: str({minLength: 1, maxLength: 64}),
      modelId: str({minLength: 1, maxLength: 128}),
    }),
  ),
  maxTurns: opt(int({minimum: 1, maximum: 64})),
  allowedSkillIds: opt(arr(str({minLength: 1, maxLength: 64}), {maxItems: 64})),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
  enableMemory: opt(bool()),
});

const submitBodySchema = obj({
  type: opt(oneOf(['input', 'continue'])),
  content: opt(str({minLength: 1, maxLength: 8192})),
  requestId: opt(str({minLength: 1, maxLength: 128})),
  whenBusy: opt(oneOf(['steer', 'followUp', 'reject'])),
  whenIdle: opt(oneOf(['run', 'reject'])),
  forcedMode: opt(
    oneOf([
      'direct_chat',
      'grounded_qa',
      'tool_action',
      'deep_research',
      'clarify',
    ]),
  ),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
  wait: opt(bool()),
});

const compactBodySchema = obj({
  instructions: opt(str({maxLength: 1024})),
});

const signalBodySchema = obj({
  key: opt(str({minLength: 1, maxLength: 128})),
  toolName: opt(str({minLength: 1, maxLength: 128})),
  args: opt(unknownSchema()),
  allow: bool(),
  reason: opt(str({maxLength: 512})),
});

@Controller('internal')
@UseGuards(ServiceTokenGuard)
export class ConversationsController {
  constructor(private readonly conversations: ConversationsService) {}

  @Post('conversations')
  @HttpCode(HttpStatus.OK)
  async ensure(
    @PiBody(ensureConversationSchema)
    body: Static<typeof ensureConversationSchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    const conversation = await this.conversations.ensureConversation(
      body,
      signal,
    );
    return {conversationId: Number(conversation.id)};
  }

  @Get('conversations/:id')
  getDetails(
    @Param('id', ParseIntPipe) id: number,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.conversations.getConversationDetails(id, signal);
  }

  @Post('conversations/:id/submissions')
  @HttpCode(HttpStatus.OK)
  submit(
    @Param('id', ParseIntPipe) id: number,
    @PiBody(submitBodySchema) body: Static<typeof submitBodySchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.conversations.submit(
      id,
      {
        type: body.type ?? 'input',
        ...(body.content !== undefined ? {content: body.content} : {}),
        ...(body.requestId !== undefined ? {requestId: body.requestId} : {}),
        ...(body.whenBusy !== undefined ? {whenBusy: body.whenBusy} : {}),
        ...(body.whenIdle !== undefined ? {whenIdle: body.whenIdle} : {}),
        ...(body.forcedMode !== undefined ? {forcedMode: body.forcedMode} : {}),
        ...(body.revokedSourceRefs !== undefined
          ? {revokedSourceRefs: body.revokedSourceRefs}
          : {}),
        ...(body.wait !== undefined ? {wait: body.wait} : {}),
      },
      signal,
    );
  }

  @Sse('conversations/:id/stream')
  stream(
    @Param('id', ParseIntPipe) id: number,
    @Query('from') fromRaw?: string,
  ): Observable<MessageEvent> {
    let fromEntryId: number | undefined;
    if (fromRaw !== undefined && fromRaw.trim() !== '') {
      const parsed = Number(fromRaw);
      if (!Number.isSafeInteger(parsed) || parsed < 0) {
        throw new BadRequestException({error: 'from 必须是非负整数 Entry ID'});
      }
      fromEntryId = parsed;
    }
    return this.conversations.stream(id, fromEntryId);
  }

  @Post('conversations/:id/abort')
  @HttpCode(HttpStatus.OK)
  abort(
    @Param('id', ParseIntPipe) id: number,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.conversations.abort(id, signal);
  }

  @Post('conversations/:id/compact')
  @HttpCode(HttpStatus.OK)
  compact(
    @Param('id', ParseIntPipe) id: number,
    @PiBody(compactBodySchema) body: Static<typeof compactBodySchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.conversations.compact(id, body.instructions, signal);
  }

  @Post('signals/:taskId')
  @HttpCode(HttpStatus.OK)
  deliverSignal(
    @Param('taskId', ParseIntPipe) taskId: number,
    @PiBody(signalBodySchema) body: Static<typeof signalBodySchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.conversations.deliverApprovalSignal(taskId, body, signal);
  }

  @Get('tasks/inspect')
  inspect(@RequestAbortSignal() signal: AbortSignal) {
    return this.conversations.inspectRuntime(signal);
  }
}
