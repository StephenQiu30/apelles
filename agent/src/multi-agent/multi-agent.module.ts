import {Module} from '@nestjs/common';
import {MultiAgentController} from './multi-agent.controller.js';
import {MultiAgentService} from './multi-agent.service.js';

@Module({
  controllers: [MultiAgentController],
  providers: [MultiAgentService],
  exports: [MultiAgentService],
})
export class MultiAgentModule {}
