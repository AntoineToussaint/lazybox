import CryptoKit
import Security
import UserNotifications

struct PushKeys: Decodable {
    let secret: String
    let runner: String
    let device: String

    static func load() throws -> Self {
        let query: [CFString: Any] = [
            kSecClass: kSecClassGenericPassword,
            kSecAttrService: "lazybox.alerts:no-auth",
            kSecAttrAccount: Data("push".utf8),
            kSecReturnData: true
        ]
        var result: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess,
              let data = result as? Data else { throw AlertError.unavailable }
        return try JSONDecoder().decode(Self.self, from: data)
    }
}

enum AlertError: Error { case unavailable }

struct Alert: Decodable {
    let title: String
    let kind: String
    let url: String

    @available(iOS 17, *)
    static func open(_ signed: String, keys: PushKeys, now: Date = Date()) throws -> Self {
        struct Envelope: Decodable {
            let Ciphertext: Data
            let Purpose, Device: String
            let At, Expires: Int64
        }
        var base64 = signed.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        while !base64.count.isMultiple(of: 4) { base64.append("=") }
        guard let data = Data(base64Encoded: base64), data.count > 64,
              let runner = Data(base64Encoded: keys.runner),
              let secret = Data(base64Encoded: keys.secret) else { throw AlertError.unavailable }
        let verifier = try Curve25519.Signing.PublicKey(rawRepresentation: runner)
        let body = data.dropFirst(64)
        guard verifier.isValidSignature(data.prefix(64), for: body) else { throw AlertError.unavailable }
        let envelope = try JSONDecoder().decode(Envelope.self, from: body)
        let box = envelope.Ciphertext
        let recipient = Data(SHA256.hash(data: Data(keys.device.utf8))).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
        let seconds = Int64(now.timeIntervalSince1970)
        guard envelope.Purpose == "send", envelope.Device == recipient, box.count >= 48,
              envelope.At <= seconds + 10, envelope.At >= seconds - 3600,
              envelope.Expires > seconds, envelope.Expires > envelope.At,
              envelope.Expires <= envelope.At + 3600 else { throw AlertError.unavailable }
        let key = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: secret)
        var receiver = try HPKE.Recipient(privateKey: key, ciphersuite: .init(kem: .Curve25519_HKDF_SHA256, kdf: .HKDF_SHA256, aead: .AES_GCM_128),
            info: Data("lazybox-push-v1".utf8), encapsulatedKey: box.prefix(32))
        return try JSONDecoder().decode(Self.self, from: receiver.open(Data(box.dropFirst(32))))
    }
}

final class NotificationService: UNNotificationServiceExtension {
    override func didReceive(_ request: UNNotificationRequest, withContentHandler complete: @escaping (UNNotificationContent) -> Void) {
        let fallback = request.content
        guard #available(iOS 17, *), let signed = fallback.userInfo["signed"] as? String,
              let keys = try? PushKeys.load(), let alert = try? Alert.open(signed, keys: keys),
              let content = fallback.mutableCopy() as? UNMutableNotificationContent else {
            complete(fallback)
            return
        }
        content.title = alert.title
        content.body = ["approval": "Approval needed", "question": "Question for you",
                        "paused": "Continuation paused", "complete": "Checklist complete · ordinary steps are self-reported",
                        "failed": "Task failed", "review": "Ready for review"][alert.kind] ?? "Open Lazybox for details"
        content.categoryIdentifier = alert.kind
        content.userInfo["body"] = ["device": keys.device, "url": alert.url, "runner": keys.runner]
        complete(content)
    }
}
