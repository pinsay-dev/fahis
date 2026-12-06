import SwiftUI

struct ContentView: View {
    @State private var lang: Lang = .ar
    @State private var user = ""
    @State private var password = ""
    @State private var hasError = false
    @State private var isReady = false
    @State private var delayTask: Task<Void, Never>?
    @State private var path: [Int] = []
    @StateObject private var link = LinkState()

    private var s: Strings { Strings.table(lang) }
    private var direction: LayoutDirection { lang == .ar ? .rightToLeft : .leftToRight }

    var body: some View {
        NavigationStack(path: $path) {
            VStack(alignment: .leading, spacing: 8) {
                Text(s.title)
                    .font(.title2)
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("title")

                Button(s.toggle) { lang = lang.toggled }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("lang_toggle")

                TextField(s.userHint, text: $user)
                    .textFieldStyle(.roundedBorder)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .accessibilityIdentifier("user")

                SecureField(s.passwordHint, text: $password)
                    .textFieldStyle(.roundedBorder)
                    .accessibilityIdentifier("password")

                Button(s.login) {
                    hasError = user.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("login")

                valueText(user, id: "echo")
                valueText(hasError ? s.errorRequired : "", id: "error")
                    .foregroundColor(.red)

                Text(s.mixed)
                    .accessibilityIdentifier("mixed")

                Button(s.delayStart) {
                    delayTask?.cancel()
                    isReady = false
                    delayTask = Task {
                        try? await Task.sleep(nanoseconds: 2_000_000_000)
                        if !Task.isCancelled { isReady = true }
                    }
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("delay_start")

                valueText(isReady ? s.ready : "", id: "delayed")

                Button(s.openList) { path.append(1) }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("open_list")

                Button("Parity") { link.query = nil; path.append(2) }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("open_parity")

                Button("Picker") { path.append(3) }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("open_picker")

                Spacer()
            }
            .padding(16)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .navigationBarHidden(true)
            .navigationDestination(for: Int.self) { screen in
                if screen == 3 {
                    PickerView { path.removeAll() }
                        .navigationBarHidden(true)
                } else if screen == 2 {
                    ParityView(link: link) { path.removeAll() }
                        .navigationBarHidden(true)
                } else {
                    ListScreen(s: s) { path.removeAll() }
                }
            }
        }
        .onOpenURL { url in
            guard url.scheme == "fahisdemo", url.host == "parity" else { return }
            link.query = url.query ?? ""
            path = [2]
        }
        .environment(\.layoutDirection, direction)
    }

    private func valueText(_ text: String, id: String) -> some View {
        Text(text)
            .frame(maxWidth: .infinity, minHeight: 22, alignment: .leading)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(text)
            .accessibilityIdentifier(id)
    }
}
