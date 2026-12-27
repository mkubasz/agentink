import HubConnection
import ProvidersCore
import ProvidersTablet
import SwiftUI
import UIComponents

struct RootView: View {
    private let providers = createTabletProviderBundle()
    private let endpoint = "http://127.0.0.1:8090"

    var body: some View {
        ZStack {
            AgentInkPalette.background.ignoresSafeArea()
            VStack(alignment: .leading, spacing: 16) {
                Text("AgentInk iPad")
                    .font(.largeTitle.bold())
                    .foregroundStyle(AgentInkPalette.foreground)
                HubStatusCardView(
                    title: "Hub Endpoint",
                    subtitle: "\(endpoint) · profile: \(providers.profile.rawValue)"
                )
            }
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }
}
