import {Module} from '@nestjs/common';
import {CommonModule} from './common/common.module.js';
import {ConversationsModule} from './conversations/conversations.module.js';
import {CoreModule} from './core/core.module.js';
import {HealthModule} from './health/health.module.js';
import {KnowledgeModule} from './knowledge/knowledge.module.js';
import {McpModule} from './mcp/mcp.module.js';
import {MemoryModule} from './memory/memory.module.js';
import {MultiAgentModule} from './multi-agent/multi-agent.module.js';
import {PiModule} from './pi/pi.module.js';
import {PrismaModule} from './prisma/prisma.module.js';
import {RoutingModule} from './routing/routing.module.js';
import {SkillsModule} from './skills/skills.module.js';
import {TasksModule} from './tasks/tasks.module.js';

@Module({
  imports: [
    CoreModule,
    CommonModule,
    PrismaModule,
    PiModule,
    HealthModule,
    RoutingModule,
    MemoryModule,
    SkillsModule,
    McpModule,
    ConversationsModule,
    KnowledgeModule,
    MultiAgentModule,
    TasksModule,
  ],
})
export class AppModule {}
