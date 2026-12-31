import { agentApi } from './agent'

export interface Room {
  id: string
  name: string
  inviteCode: string
  createdBySessionId: string
  createdAt: string
  updatedAt: string
}

export interface RoomMember {
  roomId: string
  sessionId: string
  displayName: string
  role: 'owner' | 'member'
  joinedAt: string
}

export type RoomApprovalMode = 'read-only' | 'ask' | 'auto'
export type RoomReasoningEffort = '' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'

export interface RoomAgent {
  id: string
  roomId: string
  ownerSessionId: string
  ownerName?: string
  deviceId: string
  deviceName?: string
  mentionName: string
  engine: string
  model?: string
  effort?: RoomReasoningEffort
  repoName?: string
  repoNames?: string[]
  approvalMode: RoomApprovalMode
  maxReplies?: number
  replyCount?: number
  online: boolean
  lastSeenMessageId?: string
  localTaskId?: string
  createdAt: string
  updatedAt: string
}

export interface RoomAttachment {
  name: string
  key?: string
  url?: string
  previewUrl?: string
  size?: number
  type?: string
}

export interface RoomMessage {
  id: string
  roomId: string
  kind: 'user' | 'agent_reply' | 'system'
  senderType: 'user' | 'agent' | 'system'
  senderSessionId?: string
  senderAgentId?: string
  senderName: string
  senderEngine?: string
  mentionAgentIds?: string[]
  replyToMessageId?: string
  targetAgentId?: string
  status?: '' | 'pending' | 'running' | 'waiting_approval' | 'completed' | 'failed'
  content: string
  attachments?: RoomAttachment[]
  error?: string
  createdAt: string
  updatedAt: string
}

export interface RoomSummary {
  room: Room
  memberCount: number
  agentCount: number
  onlineAgentCount: number
  runningCount: number
  lastMessage?: RoomMessage
  myRole?: string
  myDisplayName?: string
}

export interface RoomSnapshot {
  room: Room
  members: RoomMember[]
  agents: RoomAgent[]
  messages: RoomMessage[]
  mySessionId: string
  myRole: string
  myDisplayName: string
}

export const getRooms = (): Promise<{ rooms: RoomSummary[] }> =>
  agentApi.get('/agent/rooms')

export const createRoom = (name: string, displayName?: string): Promise<RoomSnapshot> =>
  agentApi.post('/agent/rooms', { name, displayName })

export const joinRoom = (inviteCode: string, displayName?: string): Promise<RoomSnapshot> =>
  agentApi.post('/agent/rooms/join', { inviteCode, displayName })

export const getRoomDetail = (id: string): Promise<RoomSnapshot> =>
  agentApi.get('/agent/rooms/detail', { params: { id } })

export const bindRoomAgent = (
  roomId: string,
  payload: {
    deviceId: string
    mentionName: string
    engine: string
    model?: string
    effort?: RoomReasoningEffort
    repoName?: string
    repoNames?: string[]
    approvalMode?: RoomApprovalMode
    maxReplies?: number
  }
): Promise<RoomSnapshot> =>
  agentApi.post('/agent/rooms/agents', payload, { params: { roomId } })

export const updateRoomAgent = (
  roomId: string,
  payload: {
    agentId: string
    mentionName?: string
    engine?: string
    model?: string
    effort?: RoomReasoningEffort
    repoName?: string
    repoNames?: string[]
    approvalMode?: RoomApprovalMode
    maxReplies?: number
    resetReplyCount?: boolean
  }
): Promise<RoomSnapshot> =>
  agentApi.patch('/agent/rooms/agents', payload, { params: { roomId } })

export const removeRoomAgent = (roomId: string, agentId: string): Promise<RoomSnapshot> =>
  agentApi.delete('/agent/rooms/agents', { params: { roomId, agentId } })

export const sendRoomMessage = (
  roomId: string,
  content: string,
  targetAgentIds?: string[],
  attachments?: RoomAttachment[]
): Promise<RoomSnapshot> =>
  agentApi.post('/agent/rooms/messages', { content, targetAgentIds, attachments }, { params: { roomId } })

export const leaveRoom = (roomId: string): Promise<{ left: boolean; dissolved?: boolean }> =>
  agentApi.post('/agent/rooms/leave', undefined, { params: { roomId } })

export const dissolveRoom = (roomId: string): Promise<{ dissolved: boolean }> =>
  agentApi.post('/agent/rooms/dissolve', undefined, { params: { roomId } })
