import Foundation
import SwiftUI

// ============================================================
// 6 Entities at octahedron vertices
// Top=Area, Bottom=MCP, +X=Room, -X=Flow, +Z=Task, -Z=Seat
// ============================================================

enum CockpitEntity: String, CaseIterable, Identifiable {
    case area, room, flow, task, seat, mcp
    var id: String { rawValue }
    var label: String {
        switch self {
        case .area: return "Area"
        case .room: return "Room"
        case .flow: return "Flow"
        case .task: return "Task"
        case .seat: return "Seat"
        case .mcp:  return "MCP"
        }
    }
    /// Octahedron vertex position (unit sphere)
    var vertex: SIMD3<Float> {
        switch self {
        case .area: return [ 0,  1,  0]
        case .mcp:  return [ 0, -1,  0]
        case .room: return [ 1,  0,  0]
        case .flow: return [-1,  0,  0]
        case .task: return [ 0,  0,  1]
        case .seat: return [ 0,  0, -1]
        }
    }
    var glyph: String {
        switch self {
        case .area: return "globe"
        case .room: return "house"
        case .flow: return "arrow.triangle.swap"
        case .task: return "square.stack.3d.up"
        case .seat: return "person.crop.square"
        case .mcp:  return "link.circle"
        }
    }
}

// ============================================================
// API response decoding — subset of cockpit JSON
// ============================================================

struct Dashboard: Decodable {
    let areaId: String
    let diagnosis: Diagnosis?
    let construction: Construction?
    let engineering: Engineering?
    let runtime: Runtime?
    let mcp: MCPPanel?

    enum CodingKeys: String, CodingKey {
        case areaId = "area_id"
        case diagnosis, construction, engineering, runtime, mcp
    }
}

struct Diagnosis: Decodable {
    let health: String
    let grid: [CellHealth]
    let issues: [Issue]
    let ok: [OkItem]
}

struct Coord: Decodable, Hashable {
    let x: String
    let y: String
    let z: String
}

struct CellHealth: Decodable, Identifiable {
    let coord: Coord
    let color: String
    let label: String
    var id: String { "\(coord.x).\(coord.y).\(coord.z)" }
}

struct Issue: Decodable, Identifiable {
    let coord: Coord
    let severity: String
    let type: String
    let message: String
    let action: String
    var id: String { "\(coord.x).\(type).\(message.prefix(20))" }
}

struct OkItem: Decodable {
    let coord: Coord
    let message: String
}

struct Construction: Decodable {
    let kernel: CKernel?
    let product: CProduct?
    let surface: [ChangeEntry]?
}
struct CKernel: Decodable {
    let roomsRegistered: Int?
    let skillsTotal: Int?
    let workflowsTotal: Int?
    let flowsEnabled: Int?
    let flowsDisabled: Int?
    let agentTokensActive: Int?
    enum CodingKeys: String, CodingKey {
        case roomsRegistered = "rooms_registered"
        case skillsTotal = "skills_total"
        case workflowsTotal = "workflows_total"
        case flowsEnabled = "flows_enabled"
        case flowsDisabled = "flows_disabled"
        case agentTokensActive = "agent_tokens_active"
    }
}
struct CProduct: Decodable {
    let taskTypesSupported: [String]?
    let roomsCapacity: [RoomCap]?
    let flowGraph: [FlowEdge]?
    let mcpsMounted: [String]?
    enum CodingKeys: String, CodingKey {
        case taskTypesSupported = "task_types_supported"
        case roomsCapacity = "rooms_capacity"
        case flowGraph = "flow_graph"
        case mcpsMounted = "mcps_mounted"
    }
}
struct RoomCap: Decodable, Identifiable {
    let roomKey: String
    let taskTypes: [String]
    let reviewPolicy: String
    var id: String { roomKey }
    enum CodingKeys: String, CodingKey {
        case roomKey = "room_key"
        case taskTypes = "task_types"
        case reviewPolicy = "review_policy"
    }
}
struct FlowEdge: Decodable, Identifiable {
    let from: String
    let to: String
    let type: String
    var id: String { "\(from)->\(to):\(type)" }
}
struct ChangeEntry: Decodable, Identifiable {
    let at: String
    let type: String
    let detail: String
    var id: String { at + type }
}

struct Engineering: Decodable {
    let kernel: EKernel?
    let product: EProduct?
    let surface: ESurface?
}
struct EKernel: Decodable {
    let instances: [String: Int]?
    let seats: [String: Int]?
    let stateTransitions24h: Int?
    let retries24h: Int?
    enum CodingKeys: String, CodingKey {
        case instances, seats
        case stateTransitions24h = "state_transitions_24h"
        case retries24h = "retries_24h"
    }
}
struct EProduct: Decodable {
    let tasksCreated: Int?
    let tasksCompleted: Int?
    let tasksFailed: Int?
    let tasksInProgress: Int?
    let artifactsProduced: Int?
    let avgTaskDurationS: Double?
    let byRoom: [RoomThroughput]?
    let flowTriggers: Int?
    enum CodingKeys: String, CodingKey {
        case tasksCreated = "tasks_created"
        case tasksCompleted = "tasks_completed"
        case tasksFailed = "tasks_failed"
        case tasksInProgress = "tasks_in_progress"
        case artifactsProduced = "artifacts_produced"
        case avgTaskDurationS = "avg_task_duration_s"
        case byRoom = "by_room"
        case flowTriggers = "flow_triggers"
    }
}
struct RoomThroughput: Decodable, Identifiable {
    let roomKey: String
    let created: Int
    let completed: Int
    let failed: Int
    let avgDurationS: Double
    var id: String { roomKey }
    enum CodingKeys: String, CodingKey {
        case roomKey = "room_key"
        case created, completed, failed
        case avgDurationS = "avg_duration_s"
    }
}
struct ESurface: Decodable {
    let liveAgents: [LiveAgent]?
    let recentEvents: [RecentEvent]?
    enum CodingKeys: String, CodingKey {
        case liveAgents = "live_agents"
        case recentEvents = "recent_events"
    }
}
struct LiveAgent: Decodable, Identifiable {
    let agentId: String
    let roomKey: String
    let currentNode: String
    let taskId: String
    let since: String
    var id: String { taskId }
    enum CodingKeys: String, CodingKey {
        case agentId = "agent_id"
        case roomKey = "room_key"
        case currentNode = "current_node"
        case taskId = "task_id"
        case since
    }
}
struct RecentEvent: Decodable, Identifiable {
    let at: String
    let event: String
    let taskId: String?
    var id: String { at + event }
    enum CodingKeys: String, CodingKey {
        case at, event
        case taskId = "task_id"
    }
}

struct Runtime: Decodable {
    let kernel: RKernel?
    let product: RProduct?
    let surface: RSurface?
}
struct RKernel: Decodable {
    let contentIntegrityViolations: Int?
    let failureReasons: [FailureCount]?
    enum CodingKeys: String, CodingKey {
        case contentIntegrityViolations = "content_integrity_violations"
        case failureReasons = "failure_reasons"
    }
}
struct FailureCount: Decodable, Identifiable {
    let reason: String
    let count: Int
    var id: String { reason }
}
struct RProduct: Decodable {
    let deliverablesApproved: Int?
    let deliverablesAutoApproved: Int?
    let avgReviewRounds: Double?
    let avgScore: Double?
    let boxItemsStored: Int?
    let boxItemsConsumed: Int?
    enum CodingKeys: String, CodingKey {
        case deliverablesApproved = "deliverables_approved"
        case deliverablesAutoApproved = "deliverables_auto_approved"
        case avgReviewRounds = "avg_review_rounds"
        case avgScore = "avg_score"
        case boxItemsStored = "box_items_stored"
        case boxItemsConsumed = "box_items_consumed"
    }
}
struct RSurface: Decodable {
    let attentionItems: [AttentionItem]?
    let summary: [String: Int]?
    enum CodingKeys: String, CodingKey {
        case attentionItems = "attention_items"
        case summary
    }
}
struct AttentionItem: Decodable, Identifiable {
    let priority: String
    let type: String
    let message: String
    var id: String { type + message.prefix(10) }
}

struct MCPPanel: Decodable {
    let mount: [MCPMount]?
    let usage: [MCPUsage]?
}
struct MCPMount: Decodable, Identifiable {
    let mcpKey: String
    let mcpType: String
    let endpoint: String
    let status: String
    var id: String { mcpKey }
    enum CodingKeys: String, CodingKey {
        case mcpKey = "mcp_key"
        case mcpType = "mcp_type"
        case endpoint, status
    }
}
struct MCPUsage: Decodable, Identifiable {
    let mcpKey: String
    let totalCalls: Int
    var id: String { mcpKey }
    enum CodingKeys: String, CodingKey {
        case mcpKey = "mcp_key"
        case totalCalls = "total_calls"
    }
}

// ============================================================
// Health color helpers
// ============================================================

extension String {
    var healthColor: Color {
        switch self {
        case "green":  return Color(red: 0.25, green: 0.73, blue: 0.31)
        case "yellow": return Color(red: 0.89, green: 0.70, blue: 0.26)
        case "red":    return Color(red: 0.97, green: 0.32, blue: 0.29)
        default:       return Color(red: 0.49, green: 0.52, blue: 0.58)
        }
    }
}

extension Dashboard {
    /// Map each CockpitEntity to its dominant health color (from diagnosis grid).
    func healthMap() -> [CockpitEntity: String] {
        var map: [CockpitEntity: String] = [:]
        guard let grid = diagnosis?.grid else { return map }
        // Product 3×3 rows (construction/engineering/runtime) → map to entities by heuristic.
        // For v0.1: use the worst color from each lifecycle column as a proxy.
        let worstColor: (String, String) -> String = { a, b in
            let rank = ["green": 0, "yellow": 1, "red": 2]
            return (rank[b] ?? 0) > (rank[a] ?? 0) ? b : a
        }

        // Area = overall diagnosis health
        map[.area] = diagnosis?.health ?? "green"

        // Room = engineering.product (by_room aggregates exist there) ∪ runtime failures
        var roomColor = "green"
        for cell in grid where cell.coord.x == "engineering" && cell.coord.y == "product" {
            roomColor = worstColor(roomColor, cell.color)
        }
        map[.room] = roomColor

        // Flow = construction.product (flow graph) ∪ runtime kernel
        var flowColor = "green"
        for cell in grid where cell.coord.x == "construction" && cell.coord.y == "product" {
            flowColor = worstColor(flowColor, cell.color)
        }
        for cell in grid where cell.coord.x == "runtime" && cell.coord.y == "kernel" {
            flowColor = worstColor(flowColor, cell.color)
        }
        map[.flow] = flowColor

        // Task = engineering.product + runtime.product
        var taskColor = "green"
        for cell in grid where cell.coord.x == "engineering" {
            taskColor = worstColor(taskColor, cell.color)
        }
        map[.task] = taskColor

        // Seat = engineering.surface (live agents, zombie check lives here)
        var seatColor = "green"
        for cell in grid where cell.coord.x == "engineering" && cell.coord.y == "surface" {
            seatColor = worstColor(seatColor, cell.color)
        }
        for cell in grid where cell.coord.x == "engineering" && cell.coord.y == "kernel" {
            seatColor = worstColor(seatColor, cell.color)
        }
        map[.seat] = seatColor

        // MCP = mcp.kernel cell
        var mcpColor = "green"
        for cell in grid where cell.coord.x == "mcp" {
            mcpColor = worstColor(mcpColor, cell.color)
        }
        map[.mcp] = mcpColor

        return map
    }

    /// Collect issues per entity.
    func issuesByEntity() -> [CockpitEntity: [Issue]] {
        var result: [CockpitEntity: [Issue]] = [:]
        guard let issues = diagnosis?.issues else { return result }
        for entity in CockpitEntity.allCases { result[entity] = [] }
        for issue in issues {
            let x = issue.coord.x
            let targets: [CockpitEntity]
            switch x {
            case "construction": targets = [.area, .flow]
            case "engineering":
                // Narrow: kernel→seat, product→task, surface→seat
                switch issue.coord.y {
                case "kernel": targets = [.seat, .task]
                case "surface": targets = [.seat]
                default: targets = [.task]
                }
            case "runtime": targets = [.task, .flow]
            case "mcp": targets = [.mcp]
            default: targets = [.area]
            }
            for t in targets {
                result[t, default: []].append(issue)
            }
            // Always bubble up to Area
            if !targets.contains(.area) {
                result[.area, default: []].append(issue)
            }
        }
        return result
    }
}
