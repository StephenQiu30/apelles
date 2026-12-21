import {Inject, Injectable} from '@nestjs/common';
import type {OnModuleDestroy} from '@nestjs/common';
import {Admin} from '@platformatic/kafka';
import {agentConfig} from '../config/agent.config.js';
import type {AgentConfig} from '../config/agent.config.js';

export const kafkaClientId = 'apelles-agent';

/** Checks live broker metadata without creating topics or advancing offsets. */
@Injectable()
export class KafkaProbe implements OnModuleDestroy {
  private readonly admin?: Admin;

  constructor(@Inject(agentConfig.KEY) config: AgentConfig) {
    if (config.brokers) {
      this.admin = new Admin({
        clientId: kafkaClientId,
        bootstrapBrokers: config.brokers,
        autocreateTopics: false,
        connectTimeout: 1000,
        requestTimeout: 1500,
        retries: 0,
      });
    }
  }

  async check(): Promise<void> {
    await this.admin?.metadata({topics: [], forceUpdate: true});
  }

  async onModuleDestroy(): Promise<void> {
    await this.admin?.close();
  }
}
