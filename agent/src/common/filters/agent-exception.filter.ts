import {Catch, HttpException, HttpStatus, Logger} from '@nestjs/common';
import type {ArgumentsHost, ExceptionFilter} from '@nestjs/common';
import {
  ConversationBusy,
  ConversationIdle,
  ReadOnlySession,
  SessionFailed,
  StorageRequestError,
} from '@earendil-works/pi-durable';
import type {FastifyReply} from 'fastify';

export class ModelNotConfiguredError extends Error {
  constructor(message = 'Pi 模型未配置') {
    super(message);
    this.name = 'ModelNotConfiguredError';
  }
}

export class RunTimeoutError extends Error {
  constructor(message = '智能体运行超时') {
    super(message);
    this.name = 'RunTimeoutError';
  }
}

/**
 * Global NestJS + Fastify exception filter translating Pi Durable, Pi AI,
 * and domain errors into consistent HTTP responses.
 */
@Catch()
export class AgentExceptionFilter implements ExceptionFilter {
  private readonly logger = new Logger(AgentExceptionFilter.name);

  catch(exception: unknown, host: ArgumentsHost): void {
    const reply = host.switchToHttp().getResponse<FastifyReply>();
    if (reply.sent) {
      return;
    }

    if (exception instanceof HttpException) {
      const status = exception.getStatus();
      const response = exception.getResponse();
      void reply
        .status(status)
        .send(typeof response === 'string' ? {error: response} : response);
      return;
    }

    if (exception instanceof ModelNotConfiguredError) {
      void reply
        .status(HttpStatus.SERVICE_UNAVAILABLE)
        .send({error: exception.message});
      return;
    }

    if (
      exception instanceof ConversationBusy ||
      exception instanceof ConversationIdle
    ) {
      void reply.status(HttpStatus.CONFLICT).send({error: exception.message});
      return;
    }

    if (exception instanceof StorageRequestError) {
      void reply
        .status(HttpStatus.BAD_REQUEST)
        .send({error: exception.message});
      return;
    }

    if (
      exception instanceof ReadOnlySession ||
      exception instanceof SessionFailed
    ) {
      void reply
        .status(HttpStatus.SERVICE_UNAVAILABLE)
        .send({error: exception.message});
      return;
    }

    if (
      exception instanceof RunTimeoutError ||
      (exception instanceof DOMException && exception.name === 'TimeoutError')
    ) {
      void reply
        .status(HttpStatus.GATEWAY_TIMEOUT)
        .send({error: '智能体运行超时'});
      return;
    }

    const message =
      exception instanceof Error ? exception.message : '智能体服务内部错误';
    this.logger.warn(`Unhandled agent error: ${message}`);
    void reply
      .status(HttpStatus.BAD_GATEWAY)
      .send({error: message || '智能体未取得完整回复'});
  }
}
