import SwiftUI

struct ListScreen: View {
    let s: Strings
    let onBack: () -> Void

    var body: some View {
        List(1...200, id: \.self) { n in
            Text(s.item(n))
                .accessibilityIdentifier("item-\(n)")
        }
        .accessibilityIdentifier("items")
        .navigationBarBackButtonHidden(true)
        .toolbar {
            ToolbarItem(placement: .navigationBarLeading) {
                Button(s.back, action: onBack)
                    .accessibilityIdentifier("back")
            }
        }
    }
}
