import {Controller, Get, ServiceUnavailableException} from '@nestjs/common';
import {KafkaProbe} from '../core/messaging/kafka.probe.js';
import {DurableHarnessService} from '../pi/durable-harness.service.js';
import {PrismaService} from '../prisma/prisma.service.js';

@Controller()
export class HealthController {
  constructor(
    private readonly prisma: PrismaService,
    private readonly harness: DurableHarnessService,
    private readonly kafka: KafkaProbe,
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
    try {
      await this.prisma.healthCheck();
    } catch {
      throw new ServiceUnavailableException({error: 'PostgreSQL 不可达'});
    }
    try {
      await this.kafka.check();
    } catch {
      throw new ServiceUnavailableException({error: 'Kafka 不可达'});
    }
    return {status: 'ok'};
  }
}
