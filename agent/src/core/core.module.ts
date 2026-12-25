import {Global, Module} from '@nestjs/common';
import {ConfigModule} from '@nestjs/config';
import {agentConfig} from './config/agent.config.js';
import {ShutdownService} from './lifecycle/shutdown.service.js';
import {KafkaProbe} from './messaging/kafka.probe.js';

@Global()
@Module({
  imports: [
    ConfigModule.forRoot({
      ignoreEnvFile: true,
      load: [agentConfig],
    }),
  ],
  providers: [KafkaProbe, ShutdownService],
  exports: [ConfigModule, KafkaProbe, ShutdownService],
})
export class CoreModule {}
