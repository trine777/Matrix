import Foundation
import Combine

@MainActor
final class CockpitAPI: ObservableObject {
    @Published var apiBase: String = UserDefaults.standard.string(forKey: "apiBase") ?? "https://matrix-os-test.fly.dev"
    @Published var token: String  = UserDefaults.standard.string(forKey: "token")  ?? ""
    @Published var areaID: String = UserDefaults.standard.string(forKey: "areaID") ?? ""

    @Published var dashboard: Dashboard?
    @Published var isLoading = false
    @Published var lastError: String?
    @Published var lastRefresh: Date?

    func save() {
        UserDefaults.standard.set(apiBase, forKey: "apiBase")
        UserDefaults.standard.set(token, forKey: "token")
        UserDefaults.standard.set(areaID, forKey: "areaID")
    }

    var isConfigured: Bool {
        !apiBase.isEmpty && !token.isEmpty && !areaID.isEmpty
    }

    func fetch() async {
        guard isConfigured else { return }
        isLoading = true
        defer { isLoading = false }

        let since = ISO8601DateFormatter().string(from: Date().addingTimeInterval(-30 * 24 * 3600))
        guard var comps = URLComponents(string: "\(apiBase)/api/cockpit") else { return }
        comps.queryItems = [
            .init(name: "area_id", value: areaID),
            .init(name: "since",   value: since),
        ]
        guard let url = comps.url else { return }

        var req = URLRequest(url: url)
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")

        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            guard let http = resp as? HTTPURLResponse, http.statusCode == 200 else {
                let code = (resp as? HTTPURLResponse)?.statusCode ?? -1
                let body = String(data: data, encoding: .utf8) ?? ""
                lastError = "HTTP \(code): \(body.prefix(200))"
                return
            }
            let decoder = JSONDecoder()
            dashboard = try decoder.decode(Dashboard.self, from: data)
            lastError = nil
            lastRefresh = Date()
        } catch {
            lastError = error.localizedDescription
        }
    }
}
