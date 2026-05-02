import SwiftUI

struct ContentView: View {
    @StateObject private var api = CockpitAPI()
    @State private var selected: CockpitEntity = .area
    @State private var showingSetup = false

    var body: some View {
        Group {
            if !api.isConfigured {
                SetupView(api: api)
            } else {
                mainView
            }
        }
        .preferredColorScheme(.dark)
    }

    var mainView: some View {
        HSplitView {
            // Left: sphere
            VStack(spacing: 0) {
                header
                sphereContainer
            }
            .frame(minWidth: 500)

            // Right: entity detail panel
            EntityPanel(entity: selected, api: api)
                .frame(minWidth: 380, idealWidth: 440, maxWidth: 500)
        }
        .task {
            // Fetch immediately, then poll every 30s.
            await api.fetch()
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 30_000_000_000)
                await api.fetch()
            }
        }
    }

    // MARK: Header

    var header: some View {
        HStack(spacing: 12) {
            Text("MATRIX COCKPIT")
                .font(.system(size: 13, weight: .bold, design: .monospaced))
                .tracking(1.5)
            Text(api.areaID)
                .font(.system(size: 12, design: .monospaced))
                .foregroundColor(.secondary)
            Spacer()
            if let health = api.dashboard?.diagnosis?.health {
                HealthBadge(health: health)
            }
            if api.isLoading {
                ProgressView().controlSize(.small)
            }
            Button { Task { await api.fetch() } } label: {
                Image(systemName: "arrow.clockwise")
            }
            .help("刷新")
            Button { showingSetup = true } label: {
                Image(systemName: "gearshape")
            }
            .help("设置")
        }
        .padding(.horizontal, 16).padding(.vertical, 10)
        .background(Color(red: 0.075, green: 0.094, blue: 0.133))
        .sheet(isPresented: $showingSetup) {
            SetupView(api: api, isSheet: true)
        }
    }

    // MARK: Sphere container

    var sphereContainer: some View {
        ZStack {
            if let dash = api.dashboard {
                SphereScene(
                    healthMap: dash.healthMap(),
                    selected: selected,
                    onSelect: { e in selected = e }
                )
            } else {
                VStack(spacing: 12) {
                    if api.lastError == nil {
                        ProgressView()
                        Text("加载驾驶舱数据…")
                            .foregroundColor(.secondary)
                            .font(.system(size: 12))
                    } else {
                        Image(systemName: "exclamationmark.triangle")
                            .font(.system(size: 40))
                            .foregroundColor(.red)
                        Text("无法加载")
                            .font(.system(size: 14, weight: .semibold))
                        Text(api.lastError ?? "")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundColor(.secondary)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal, 40)
                        Button("重试") { Task { await api.fetch() } }
                            .buttonStyle(.borderedProminent)
                    }
                }
            }

            // CockpitEntity labels overlay
            VStack {
                Spacer()
                HStack(spacing: 8) {
                    ForEach(CockpitEntity.allCases) { e in
                        EntityChip(entity: e,
                                   color: api.dashboard?.healthMap()[e] ?? "green",
                                   selected: selected == e)
                            .onTapGesture { selected = e }
                    }
                }
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(Color.black.opacity(0.4))
                .cornerRadius(8)
                .padding(16)
            }

            // Error banner
            if let err = api.lastError {
                VStack {
                    Text(err).font(.system(size: 11))
                        .foregroundColor(.white)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .background(Color.red.opacity(0.85))
                        .cornerRadius(4)
                        .padding(.top, 12)
                    Spacer()
                }
            }
        }
    }
}

// ============================================================
// Health badge
// ============================================================

struct HealthBadge: View {
    let health: String
    var body: some View {
        Text(health.uppercased())
            .font(.system(size: 11, weight: .bold, design: .monospaced))
            .tracking(1)
            .padding(.horizontal, 10).padding(.vertical, 4)
            .background(health.healthColor.opacity(0.18))
            .foregroundColor(health.healthColor)
            .overlay(
                RoundedRectangle(cornerRadius: 4)
                    .stroke(health.healthColor, lineWidth: 1)
            )
            .cornerRadius(4)
    }
}

// ============================================================
// CockpitEntity chip
// ============================================================

struct EntityChip: View {
    let entity: CockpitEntity
    let color: String
    let selected: Bool

    var body: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(color.healthColor)
                .frame(width: 8, height: 8)
            Text(entity.label)
                .font(.system(size: 12, weight: selected ? .semibold : .regular))
        }
        .padding(.horizontal, 12).padding(.vertical, 6)
        .background(selected ? Color.blue.opacity(0.25) : Color.white.opacity(0.06))
        .overlay(
            RoundedRectangle(cornerRadius: 4)
                .stroke(selected ? Color.blue : Color.white.opacity(0.1), lineWidth: 1)
        )
        .cornerRadius(4)
    }
}

// ============================================================
// Setup view
// ============================================================

struct SetupView: View {
    @ObservedObject var api: CockpitAPI
    var isSheet: Bool = false
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Field?

    enum Field: Hashable { case api, token, area }

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text("Matrix Cockpit 设置")
                .font(.title2).bold()

            VStack(alignment: .leading, spacing: 6) {
                Text("API 地址").font(.caption).foregroundColor(.secondary)
                TextField("https://matrix-os-test.fly.dev", text: $api.apiBase)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .focused($focused, equals: .api)
                    .onSubmit { focused = .token }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("JWT Token").font(.caption).foregroundColor(.secondary)
                TextField("粘贴 Bearer token", text: $api.token)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 11, design: .monospaced))
                    .focused($focused, equals: .token)
                    .onSubmit { focused = .area }
                if !api.token.isEmpty {
                    Text("长度: \(api.token.count)")
                        .font(.system(size: 9, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("Area ID").font(.caption).foregroundColor(.secondary)
                TextField("area-xxx", text: $api.areaID)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .focused($focused, equals: .area)
                    .onSubmit { submit() }
            }

            HStack(spacing: 12) {
                Spacer()
                if isSheet {
                    Button("取消") { dismiss() }
                }
                Button("连接") { submit() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!api.isConfigured)
                    .buttonStyle(.borderedProminent)
            }
        }
        .padding(32)
        .frame(width: 520)
        .onAppear {
            // Delay to ensure window is ready for focus
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
                focused = api.apiBase.isEmpty ? .api : (api.token.isEmpty ? .token : .area)
            }
        }
    }

    private func submit() {
        guard api.isConfigured else { return }
        api.save()
        Task { await api.fetch() }
        if isSheet { dismiss() }
    }
}
