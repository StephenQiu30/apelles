import {Module} from '@nestjs/common';
import {McpModule} from '../mcp/mcp.module.js';
import {MemoryModule} from '../memory/memory.module.js';
import {RoutingModule} from '../routing/routing.module.js';
import {SkillsModule} from '../skills/skills.module.js';
import {ConversationsController} from './conversations.controller.js';
import {ConversationsService} from './conversations.service.js';
import {RunsCompatController} from './runs-compat.controller.js';

@Module({
  imports: [RoutingModule, MemoryModule, SkillsModule, McpModule],
  controllers: [ConversationsController, RunsCompatController],
  providers: [ConversationsService],
  exports: [ConversationsService],
})
export class ConversationsModule {}
