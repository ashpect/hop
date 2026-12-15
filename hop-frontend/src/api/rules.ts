import { api } from "../lib/api";
import { appTime } from "../lib/format";
import type {
  RevokeRuleRequest,
  Rule,
  RuleCardRequest,
  RuleConversationResponse,
  RuleMessageRequest,
  RulesListResponse,
} from "../types";

export const getRules = () => api.get<RulesListResponse>("/rules");
export const getRule = (id: number) => api.get<Rule>(`/rules/detail?id=${id}`);
// revoke also revokes the grants this rule made; sentence is Hop's answer from now on
export const revokeRule = (body: RevokeRuleRequest) =>
  api.post<{ status: string; sentence: string }>("/rules/revoke", body);

/* ---- the rule conversation: each call answers { conversation } with all its messages ---- */
export const getRuleConversation = () => api.get<RuleConversationResponse>("/rules/conversation");
// one turn: the request stays open until Hop answers (up to about 100 s)
export const sendRuleMessage = (text: string) =>
  api.post<RuleConversationResponse>("/rules/conversation/message", { text, time: appTime() } satisfies RuleMessageRequest);
export const acceptRuleCard = (card_id: string) =>
  api.post<RuleConversationResponse>("/rules/conversation/accept", { card_id } satisfies RuleCardRequest);
export const editRuleCard = (card_id: string) =>
  api.post<RuleConversationResponse>("/rules/conversation/edit", { card_id } satisfies RuleCardRequest);
// "New rule": drops the open conversation; no body
export const closeRuleConversation = () => api.post<RuleConversationResponse>("/rules/conversation/close");
