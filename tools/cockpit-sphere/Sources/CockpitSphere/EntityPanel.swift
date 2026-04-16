import SwiftUI

// ============================================================
// Right-side panel: renders selected entity's data.
// ============================================================

struct EntityPanel: View {
    let entity: CockpitEntity
    @ObservedObject var api: CockpitAPI

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if let dash = api.dashboard {
                    entityContent(dash: dash)
                    issuesSection(dash: dash)
                } else {
                    Text("无数据").foregroundColor(.secondary).font(.system(size: 12))
                }
            }
            .padding(20)
        }
        .background(Color(red: 0.075, green: 0.094, blue: 0.133))
    }

    var header: some View {
        HStack(spacing: 10) {
            Image(systemName: entity.glyph)
                .font(.system(size: 18))
                .foregroundColor(.blue)
            Text(entity.label.uppercased())
                .font(.system(size: 16, weight: .bold, design: .monospaced))
                .tracking(2)
            Spacer()
            if let color = api.dashboard?.healthMap()[entity] {
                Circle().fill(color.healthColor).frame(width: 12, height: 12)
            }
        }
    }

    @ViewBuilder
    func entityContent(dash: Dashboard) -> some View {
        switch entity {
        case .area: areaView(dash)
        case .room: roomView(dash)
        case .flow: flowView(dash)
        case .task: taskView(dash)
        case .seat: seatView(dash)
        case .mcp:  mcpView(dash)
        }
    }

    // MARK: Area

    func areaView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("总览")
            if let c = d.construction?.kernel {
                Metric("Rooms", "\(c.roomsRegistered ?? 0)")
                Metric("Skills", "\(c.skillsTotal ?? 0)")
                Metric("Workflows", "\(c.workflowsTotal ?? 0)")
                Metric("Flows enabled", "\(c.flowsEnabled ?? 0) / \((c.flowsEnabled ?? 0) + (c.flowsDisabled ?? 0))")
                Metric("Agent tokens", "\(c.agentTokensActive ?? 0) active")
            }
            if let e = d.engineering?.product {
                sectionTitle("吞吐")
                Metric("Tasks", "\(e.tasksCreated ?? 0) created / \(e.tasksCompleted ?? 0) done / \(e.tasksFailed ?? 0) failed")
                Metric("Artifacts", "\(e.artifactsProduced ?? 0)")
                if let avg = e.avgTaskDurationS {
                    Metric("Avg duration", String(format: "%.1f min", avg / 60))
                }
            }
            if let r = d.runtime?.product {
                sectionTitle("交付")
                Metric("Approved", "\(r.deliverablesApproved ?? 0)")
                Metric("Box stored", "\(r.boxItemsStored ?? 0) / consumed \(r.boxItemsConsumed ?? 0)")
            }
        }
    }

    // MARK: Room

    func roomView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("Room 列表")
            ForEach(d.engineering?.product?.byRoom ?? []) { r in
                RoomRow(r: r)
            }
            if (d.engineering?.product?.byRoom ?? []).isEmpty {
                Text("无数据").foregroundColor(.secondary).font(.system(size: 12))
            }
        }
    }

    // MARK: Flow

    func flowView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("Flow 规则")
            if let flows = d.construction?.product?.flowGraph, !flows.isEmpty {
                ForEach(flows) { f in
                    HStack(spacing: 8) {
                        Text(f.from).font(.system(size: 12, design: .monospaced))
                        Image(systemName: "arrow.right").foregroundColor(.blue)
                        Text(f.to).font(.system(size: 12, design: .monospaced))
                        Spacer()
                        Text("[\(f.type)]").font(.system(size: 10, design: .monospaced)).foregroundColor(.secondary)
                    }
                    .padding(8)
                    .background(Color.white.opacity(0.04))
                    .cornerRadius(4)
                }
            } else {
                Text("无 flow 定义").foregroundColor(.secondary).font(.system(size: 12))
            }
            if let t = d.engineering?.product?.flowTriggers {
                Metric("Flow triggers", "\(t)")
            }
        }
    }

    // MARK: Task

    func taskView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("Task 概况")
            if let e = d.engineering?.product {
                HStack(spacing: 10) {
                    StatBox("Created", "\(e.tasksCreated ?? 0)", .blue)
                    StatBox("Done",    "\(e.tasksCompleted ?? 0)", .green)
                    StatBox("Failed",  "\(e.tasksFailed ?? 0)", .red)
                }
            }
            sectionTitle("进行中")
            let live = d.engineering?.surface?.liveAgents ?? []
            if live.isEmpty {
                Text("无活跃 task").foregroundColor(.secondary).font(.system(size: 12))
            } else {
                ForEach(live) { a in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(a.taskId).font(.system(size: 11, design: .monospaced))
                        Text("\(a.roomKey) / \(a.currentNode)")
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                    }
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.white.opacity(0.04))
                    .cornerRadius(4)
                }
            }
        }
    }

    // MARK: Seat

    func seatView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("Seat 状态")
            if let seats = d.engineering?.kernel?.seats {
                ForEach(seats.sorted(by: { $0.key < $1.key }), id: \.key) { k, v in
                    HStack {
                        Circle().fill(k == "heartbeat_lost" ? Color.red : (k == "occupied" ? Color.yellow : Color.green.opacity(0.6)))
                            .frame(width: 8, height: 8)
                        Text(k).font(.system(size: 12, design: .monospaced))
                        Spacer()
                        Text("\(v)").font(.system(size: 12, weight: .semibold))
                    }
                }
            }
            sectionTitle("占用 Agent")
            let live = d.engineering?.surface?.liveAgents ?? []
            ForEach(live) { a in
                let days = daysSince(a.since)
                let isZombie = days > 1
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(a.agentId).font(.system(size: 11, design: .monospaced))
                        Spacer()
                        if isZombie {
                            Text("⚠ \(String(format: "%.1f", days))d")
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundColor(.red)
                        } else {
                            Text(String(format: "%.1fd", days))
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundColor(.secondary)
                        }
                    }
                    Text("\(a.roomKey) / \(a.currentNode)")
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                }
                .padding(8)
                .background(isZombie ? Color.red.opacity(0.1) : Color.white.opacity(0.04))
                .cornerRadius(4)
            }
        }
    }

    // MARK: MCP

    func mcpView(_ d: Dashboard) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionTitle("MCP 挂载")
            let mounts = d.mcp?.mount ?? []
            if mounts.isEmpty {
                Text("此 Area 无 MCP 挂载").foregroundColor(.secondary).font(.system(size: 12))
            } else {
                ForEach(mounts) { m in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(m.mcpKey).font(.system(size: 12, weight: .semibold, design: .monospaced))
                            Spacer()
                            Text(m.status)
                                .font(.system(size: 10, design: .monospaced))
                                .padding(.horizontal, 6).padding(.vertical, 2)
                                .background(m.status == "active" ? Color.green.opacity(0.2) : Color.yellow.opacity(0.2))
                                .cornerRadius(3)
                        }
                        Text("\(m.mcpType) · \(m.endpoint)")
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundColor(.secondary)
                    }
                    .padding(8)
                    .background(Color.white.opacity(0.04))
                    .cornerRadius(4)
                }
            }
        }
    }

    // MARK: Issues section

    func issuesSection(dash: Dashboard) -> some View {
        let byEntity = dash.issuesByEntity()
        let issues = byEntity[entity] ?? []
        return Group {
            if !issues.isEmpty {
                sectionTitle("诊断 (\(issues.count))")
                ForEach(issues) { i in
                    IssueRow(issue: i)
                }
            }
        }
    }

    // MARK: Helpers

    func sectionTitle(_ text: String) -> some View {
        Text(text)
            .font(.system(size: 10, weight: .semibold, design: .monospaced))
            .tracking(1.5)
            .foregroundColor(.secondary)
            .padding(.top, 6)
    }

    func daysSince(_ iso: String) -> Double {
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        guard let date = fmt.date(from: iso) ?? ISO8601DateFormatter().date(from: iso) else { return 0 }
        return Date().timeIntervalSince(date) / 86400
    }
}

// ============================================================
// Sub-components
// ============================================================

struct Metric: View {
    let label: String
    let value: String
    init(_ label: String, _ value: String) { self.label = label; self.value = value }
    var body: some View {
        HStack {
            Text(label).font(.system(size: 12)).foregroundColor(.secondary)
            Spacer()
            Text(value).font(.system(size: 12, weight: .semibold, design: .monospaced))
        }
    }
}

struct StatBox: View {
    let label: String
    let value: String
    let color: Color
    init(_ label: String, _ value: String, _ color: Color) {
        self.label = label; self.value = value; self.color = color
    }
    var body: some View {
        VStack(spacing: 4) {
            Text(value).font(.system(size: 20, weight: .bold, design: .monospaced))
            Text(label).font(.system(size: 10)).foregroundColor(.secondary)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 10)
        .background(color.opacity(0.15))
        .overlay(
            RoundedRectangle(cornerRadius: 4)
                .stroke(color.opacity(0.5), lineWidth: 1)
        )
        .cornerRadius(4)
    }
}

struct RoomRow: View {
    let r: RoomThroughput
    var failRate: Double { r.created > 0 ? Double(r.failed) / Double(r.created) : 0 }
    var color: Color {
        if failRate > 0.5 { return .red }
        if failRate > 0.3 { return .yellow }
        return .green
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Circle().fill(color).frame(width: 8, height: 8)
                Text(r.roomKey).font(.system(size: 12, weight: .semibold, design: .monospaced))
                Spacer()
                Text("\(Int(failRate * 100))% fail")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundColor(color)
            }
            Text("\(r.created) tasks · \(r.completed) done · \(r.failed) failed · avg \(String(format: "%.1f", r.avgDurationS / 60)) min")
                .font(.system(size: 10))
                .foregroundColor(.secondary)
        }
        .padding(8)
        .background(Color.white.opacity(0.04))
        .cornerRadius(4)
    }
}

struct IssueRow: View {
    let issue: Issue
    var color: Color {
        switch issue.severity {
        case "high": return .red
        case "medium": return .yellow
        default: return .gray
        }
    }
    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Text(issue.severity.uppercased())
                .font(.system(size: 9, weight: .bold, design: .monospaced))
                .foregroundColor(.black)
                .padding(.horizontal, 5).padding(.vertical, 2)
                .background(color)
                .cornerRadius(3)
            VStack(alignment: .leading, spacing: 2) {
                Text(issue.message).font(.system(size: 11))
                Text("→ \(issue.action)")
                    .font(.system(size: 10))
                    .foregroundColor(.secondary)
            }
        }
        .padding(8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(color.opacity(0.08))
        .overlay(
            Rectangle().frame(width: 3).foregroundColor(color),
            alignment: .leading
        )
        .cornerRadius(4)
    }
}
