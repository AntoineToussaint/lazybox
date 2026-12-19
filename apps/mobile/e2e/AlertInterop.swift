// Reads an ephemeral Runner fixture on stdin. Uses the extension's actual
// decoder without an app, keychain entitlement or notification permission.
import Foundation

@main
struct AlertInterop {
    struct Fixture: Decodable {
        let keys: PushKeys
        let signed: String
    }

    static func main() throws {
        let data = FileHandle.standardInput.readDataToEndOfFile()
        let fixture = try JSONDecoder().decode(Fixture.self, from: data)
        let alert = try Alert.open(fixture.signed, keys: fixture.keys)
        guard alert.title == "private conversation", alert.kind == "approval",
              alert.url == "/?view=remote&session=abc" else { throw AlertError.unavailable }
        let other = PushKeys(secret: fixture.keys.secret, runner: fixture.keys.runner, device: "other")
        guard (try? Alert.open(fixture.signed, keys: other)) == nil,
              (try? Alert.open(fixture.signed, keys: fixture.keys, now: Date().addingTimeInterval(3700))) == nil,
              (try? Alert.open(fixture.signed, keys: fixture.keys, now: Date().addingTimeInterval(-300))) == nil else {
            throw AlertError.unavailable
        }
        let corrupted = (fixture.signed.first == "A" ? "B" : "A") + fixture.signed.dropFirst()
        if (try? Alert.open(corrupted, keys: fixture.keys)) != nil { throw AlertError.unavailable }
    }
}
