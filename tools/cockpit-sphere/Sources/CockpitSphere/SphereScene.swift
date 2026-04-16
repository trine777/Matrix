import SwiftUI
import RealityKit

// ============================================================
// RealityKit 3D sphere: central wireframe sphere + 6 entity
// markers at octahedron vertices, connected by edges.
// ============================================================

struct SphereScene: View {
    let healthMap: [CockpitEntity: String]
    let selected: CockpitEntity?
    let onSelect: (CockpitEntity) -> Void

    @State private var rotation: Float = 0
    @State private var dragStart: CGPoint?
    @State private var dragRotation: SIMD2<Float> = [0, 0]

    var body: some View {
        RealityView { content in
            let root = RealityKit.Entity()
            content.add(root)

            // Central wireframe-like sphere (semi-transparent).
            let coreMesh = MeshResource.generateSphere(radius: 0.45)
            let coreMat = SimpleMaterial(color: .init(red: 0.15, green: 0.2, blue: 0.3, alpha: 0.25),
                                         roughness: 0.3, isMetallic: false)
            let core = ModelEntity(mesh: coreMesh, materials: [coreMat])
            core.name = "core"
            root.addChild(core)

            // Inner darker sphere for contrast.
            let innerMesh = MeshResource.generateSphere(radius: 0.42)
            let innerMat = SimpleMaterial(color: .init(red: 0.04, green: 0.06, blue: 0.09, alpha: 1.0),
                                          roughness: 0.8, isMetallic: false)
            let inner = ModelEntity(mesh: innerMesh, materials: [innerMat])
            root.addChild(inner)

            // 6 entity markers at octahedron vertices.
            for entity in CockpitEntity.allCases {
                let color = nsColor(for: healthMap[entity] ?? "green")
                let markerMesh = MeshResource.generateSphere(radius: 0.14)
                let markerMat = SimpleMaterial(color: color, roughness: 0.25, isMetallic: false)
                let marker = ModelEntity(mesh: markerMesh, materials: [markerMat])
                marker.name = "marker.\(entity.rawValue)"
                let pos = entity.vertex
                marker.position = SIMD3<Float>(pos.x, pos.y, pos.z) * 1.2
                // Collision for tap
                marker.components.set(InputTargetComponent())
                marker.components.set(CollisionComponent(shapes: [.generateSphere(radius: 0.14)]))
                root.addChild(marker)

                // Edge from core to marker.
                let edge = makeEdge(from: .zero, to: marker.position)
                root.addChild(edge)
            }

            // Ambient lighting.
            let light = RealityKit.Entity()
            light.components.set(DirectionalLightComponent(color: .white, intensity: 2500))
            light.look(at: [0,0,0], from: [1, 2, 1], relativeTo: nil)
            root.addChild(light)

            // Initial camera angle.
            root.transform.rotation = simd_quatf(angle: 0.3, axis: [1, 0, 0])
        } update: { content in
            // Re-color markers when healthMap changes.
            guard let root = content.entities.first else { return }
            for entity in CockpitEntity.allCases {
                if let marker = root.findEntity(named: "marker.\(entity.rawValue)") as? ModelEntity {
                    let color = nsColor(for: healthMap[entity] ?? "green")
                    var mat = SimpleMaterial()
                    mat.color = .init(tint: color)
                    mat.metallic = 0.1
                    mat.roughness = .float(0.25)
                    // Selection: emissive highlight
                    if selected == entity {
                        marker.scale = [1.3, 1.3, 1.3]
                    } else {
                        marker.scale = [1.0, 1.0, 1.0]
                    }
                    marker.model?.materials = [mat]
                }
            }
            // Apply drag rotation
            root.transform.rotation =
                simd_quatf(angle: dragRotation.x, axis: [0, 1, 0]) *
                simd_quatf(angle: dragRotation.y, axis: [1, 0, 0])
        }
        .gesture(
            SpatialTapGesture()
                .targetedToAnyEntity()
                .onEnded { value in
                    let name = value.entity.name
                    if name.hasPrefix("marker.") {
                        let key = String(name.dropFirst("marker.".count))
                        if let e = CockpitEntity(rawValue: key) { onSelect(e) }
                    }
                }
        )
        .gesture(
            DragGesture()
                .onChanged { g in
                    if dragStart == nil { dragStart = g.startLocation }
                    let dx = Float(g.translation.width) * 0.01
                    let dy = Float(g.translation.height) * 0.01
                    dragRotation = [dragRotation.x + dx * 0.02, dragRotation.y + dy * 0.02]
                    // Reset baseline per drag
                    if g.predictedEndLocation == g.location { dragStart = nil }
                }
                .onEnded { _ in dragStart = nil }
        )
        .background(
            RadialGradient(
                colors: [Color(red: 0.05, green: 0.08, blue: 0.13),
                         Color(red: 0.02, green: 0.03, blue: 0.05)],
                center: .center, startRadius: 50, endRadius: 500
            )
        )
    }

    private func nsColor(for health: String) -> NSColor {
        switch health {
        case "green":  return NSColor(red: 0.25, green: 0.73, blue: 0.31, alpha: 1.0)
        case "yellow": return NSColor(red: 0.89, green: 0.70, blue: 0.26, alpha: 1.0)
        case "red":    return NSColor(red: 0.97, green: 0.32, blue: 0.29, alpha: 1.0)
        default:       return NSColor(red: 0.49, green: 0.52, blue: 0.58, alpha: 1.0)
        }
    }

    private func makeEdge(from a: SIMD3<Float>, to b: SIMD3<Float>) -> ModelEntity {
        let mid = (a + b) * 0.5
        let diff = b - a
        let length = simd_length(diff)
        let mesh = MeshResource.generateBox(size: [0.006, length, 0.006])
        let mat = SimpleMaterial(color: .init(red: 0.2, green: 0.3, blue: 0.5, alpha: 0.6),
                                 roughness: 0.5, isMetallic: false)
        let edge = ModelEntity(mesh: mesh, materials: [mat])
        edge.position = mid
        // Orient cylinder along diff axis.
        let up: SIMD3<Float> = [0, 1, 0]
        let dir = simd_normalize(diff)
        let dot = simd_dot(up, dir)
        if abs(dot - 1) < 0.0001 {
            // already aligned
        } else if abs(dot + 1) < 0.0001 {
            edge.transform.rotation = simd_quatf(angle: .pi, axis: [1, 0, 0])
        } else {
            let axis = simd_normalize(simd_cross(up, dir))
            let angle = acos(dot)
            edge.transform.rotation = simd_quatf(angle: angle, axis: axis)
        }
        return edge
    }
}
