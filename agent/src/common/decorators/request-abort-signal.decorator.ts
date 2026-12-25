import {createParamDecorator} from '@nestjs/common';
import type {ExecutionContext} from '@nestjs/common';
import type {FastifyReply} from 'fastify';

/**
 * Native NestJS parameter decorator returning an `AbortSignal` bound to the
 * active Fastify request/reply lifecycle, eliminating raw `reply.raw` plumbing in controllers.
 */
export const RequestAbortSignal = createParamDecorator(
  (_data: unknown, ctx: ExecutionContext): AbortSignal => {
    const reply = ctx.switchToHttp().getResponse<FastifyReply>();
    const controller = new AbortController();
    const raw = reply.raw;
    const onClose = () => {
      if (!raw.writableEnded) {
        controller.abort();
      }
    };
    const cleanup = () => {
      raw.off('close', onClose);
      raw.off('finish', cleanup);
    };
    if (raw.destroyed) {
      controller.abort();
    } else {
      raw.once('close', onClose);
      raw.once('finish', cleanup);
    }
    return controller.signal;
  },
);
