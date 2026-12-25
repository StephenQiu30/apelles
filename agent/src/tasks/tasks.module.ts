import {Module} from '@nestjs/common';
import {ConversationsModule} from '../conversations/conversations.module.js';
import {StepWorker} from './step.worker.js';

@Module({
  imports: [ConversationsModule],
  providers: [StepWorker],
})
export class TasksModule {}
