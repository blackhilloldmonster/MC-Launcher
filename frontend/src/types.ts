export type InstanceStatus = 'ready' | 'missing' | 'checking'
export type InstanceIcon = 'grass' | 'sky' | 'stone'

export interface Instance {
  id: string
  name: string
  playerName: string
  version: string
  java: number
  status: InstanceStatus
  world: string
  icon: InstanceIcon
  memoryMB: number
  autoBackup: boolean
  backupKeep: number
}

export interface LogLine {
  time: string
  level: 'INFO' | 'WARN' | 'ERROR'
  text: string
}
