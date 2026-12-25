import {
  Controller,
  Get,
  Inject,
  Optional,
  ServiceUnavailableException,
} from '@nestjs/common';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {KafkaProbe} from '../core/messaging/kafka.probe.js';
import {DurableHarnessService} from '../pi/durable-harness.service.js';
import {PrismaService} from '../prisma/prisma.service.js';

@Controller()
export class HealthController {
  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    private readonly harness: DurableHarnessService,
    private readonly kafka: KafkaProbe,
    @Optional() private readonly prisma?: PrismaService,
  ) {}

  @Get('health')
  health() {
    return {status: 'ok'};
  }

  @Get('ready')
  async ready() {
    if (!this.harness.isReady()) {
      throw new ServiceUnavailableException({
        error: 'Pi Durable Harness 未就绪',
      });
    }
    if (this.config.storageMode === 'prisma') {
      if (!this.prisma) {
        throw new ServiceUnavailableException({error: 'Prisma 未初始化'});
      }
      try {
        await this.prisma.healthCheck();
      } catch {
        throw new ServiceUnavailableException({error: 'PostgreSQL 不可达'});
      }
    }
    try {
      await this.kafka.check();
    } catch {
      throw new ServiceUnavailableException({error: 'Kafka 不可达'});
    }
    return {status: 'ok'};
  }
}
