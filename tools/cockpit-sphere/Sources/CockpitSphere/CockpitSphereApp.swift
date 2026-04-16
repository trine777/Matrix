import SwiftUI

@main
struct CockpitSphereApp: App {
    var body: some Scene {
        WindowGroup("Matrix Cockpit Sphere") {
            ContentView()
                .frame(minWidth: 1100, minHeight: 720)
        }
        .defaultSize(width: 1280, height: 820)
        .windowResizability(.contentMinSize)
    }
}
