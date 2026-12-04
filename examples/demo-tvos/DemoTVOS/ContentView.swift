import SwiftUI

struct ContentView: View {
    @State private var lang: Lang = .ar
    @State private var selected: Int?
    @State private var backCount = 0
    @State private var search = ""
    @FocusState private var focus: Int?

    private let columns = Array(repeating: GridItem(.flexible(), spacing: 40), count: 3)

    var body: some View {
        let s = Strings.table(lang)
        VStack(spacing: 40) {
            HStack(spacing: 40) {
                Text(s.title)
                    .font(.largeTitle)
                    .accessibilityIdentifier("home-title")
                Spacer()
                Button(s.toggle) {
                    lang = lang.toggled
                }
                .accessibilityIdentifier("lang-toggle")
            }

            LazyVGrid(columns: columns, spacing: 40) {
                ForEach(1...6, id: \.self) { n in
                    Button {
                        selected = n
                    } label: {
                        Text(s.card(n))
                            .frame(maxWidth: .infinity, minHeight: 120)
                    }
                    .focused($focus, equals: n)
                    .accessibilityIdentifier("card-\(n)")
                }
            }

            Text(selected.map { s.selected($0) } ?? s.selectedNoneText)
                .accessibilityIdentifier("selected-label")

            TextField(s.search, text: $search)
                .accessibilityIdentifier("search-field")

            Text(s.back(backCount))
                .accessibilityIdentifier("back-count")
        }
        .padding(80)
        .environment(\.layoutDirection, lang == .ar ? .rightToLeft : .leftToRight)
        .defaultFocus($focus, 1)
        .onExitCommand(perform: backCount < 3 ? { backCount += 1 } : nil)
    }
}
