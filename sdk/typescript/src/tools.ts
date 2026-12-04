import { randomUUID } from "node:crypto";
import type { FahisClient } from "./client.js";
import type {
  AssertStateData, AssertStateInput, EndSessionData, EndSessionInput, ExecuteBatchData, ExecuteBatchInput,
  GetScreenData, GetScreenInput, PressDpadData, PressDpadInput, SaveTestData, SaveTestInput, StartSessionData,
  StartSessionInput, WaitForData, WaitForInput,
} from "./generated.js";

type WithOptionalRequestId<T extends { requestId: string }> = Omit<T, "requestId"> & { requestId?: string };

function withId<T extends { requestId: string }>(input: WithOptionalRequestId<T>): T {
  return { ...input, requestId: input.requestId ?? randomUUID() } as T;
}

export function startSession(c: FahisClient, input: WithOptionalRequestId<StartSessionInput>): Promise<StartSessionData> {
  return c.call("start_session", withId<StartSessionInput>(input));
}
export function getScreen(c: FahisClient, input: GetScreenInput): Promise<GetScreenData> {
  return c.call("get_screen", input);
}
export function executeBatch(c: FahisClient, input: WithOptionalRequestId<ExecuteBatchInput>): Promise<ExecuteBatchData> {
  return c.call("execute_batch", withId<ExecuteBatchInput>(input));
}
export function waitFor(c: FahisClient, input: WaitForInput): Promise<WaitForData> {
  return c.call("wait_for", input);
}
export function assertState(c: FahisClient, input: AssertStateInput): Promise<AssertStateData> {
  return c.call("assert_state", input);
}
export function pressDpad(c: FahisClient, input: WithOptionalRequestId<PressDpadInput>): Promise<PressDpadData> {
  return c.call("press_dpad", withId<PressDpadInput>(input));
}
export function saveTest(c: FahisClient, input: WithOptionalRequestId<SaveTestInput>): Promise<SaveTestData> {
  return c.call("save_test", withId<SaveTestInput>(input));
}
export function endSession(c: FahisClient, input: EndSessionInput): Promise<EndSessionData> {
  return c.call("end_session", input);
}
