import {timingSafeEqual} from 'node:crypto';
import {
  Inject,
  Injectable,
  ServiceUnavailableException,
  UnauthorizedException,
} from '@nestjs/common';
import type {CanActivate, ExecutionContext} from '@nestjs/common';
import type {FastifyRequest} from 'fastify';
import {agentConfig} from '../../core/config/agent.config.js';
import type {AgentConfig} from '../../core/config/agent.config.js';

@Injectable()
export class ServiceTokenGuard implements CanActivate {
  private readonly expected?: Buffer;

  constructor(@Inject(agentConfig.KEY) config: AgentConfig) {
    if (config.token) {
      this.expected = Buffer.from('Bearer ' + config.token);
    }
  }

  canActivate(context: ExecutionContext): boolean {
    if (!this.expected) {
      throw new ServiceUnavailableException({error: '服务令牌未配置'});
    }
    const request = context.switchToHttp().getRequest<FastifyRequest>();
    const supplied = Buffer.from(request.headers.authorization ?? '');
    if (
      supplied.length !== this.expected.length ||
      !timingSafeEqual(supplied, this.expected)
    ) {
      throw new UnauthorizedException({error: '服务令牌无效'});
    }
    return true;
  }
}
