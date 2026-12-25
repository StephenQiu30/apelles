import {Module} from '@nestjs/common';
import {KnowledgeRunsController} from './knowledge-runs.controller.js';
import {KnowledgeRunsService} from './knowledge-runs.service.js';

@Module({
  controllers: [KnowledgeRunsController],
  providers: [KnowledgeRunsService],
  exports: [KnowledgeRunsService],
})
export class KnowledgeModule {}
