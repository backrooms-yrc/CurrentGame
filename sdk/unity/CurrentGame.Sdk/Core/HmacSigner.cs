using System;
using System.Security.Cryptography;
using System.Text;

namespace CurrentGame.Sdk.Core
{
    public static class HmacSigner
    {
        public static string Sha256Hex(byte[] data)
        {
            using var sha = SHA256.Create();
            return ToHex(sha.ComputeHash(data));
        }

        public static string CanonicalString(string method, string pathWithQuery, string timestamp, string nonce, byte[] body)
        {
            return method.ToUpperInvariant() + "\n" +
                   pathWithQuery + "\n" +
                   timestamp + "\n" +
                   nonce + "\n" +
                   Sha256Hex(body);
        }

        public static string ComputeSignature(string secret, string method, string pathWithQuery, string timestamp, string nonce, byte[] body)
        {
            var canonical = CanonicalString(method, pathWithQuery, timestamp, nonce, body);
            using var hmac = new HMACSHA256(Encoding.UTF8.GetBytes(secret));
            return ToHex(hmac.ComputeHash(Encoding.UTF8.GetBytes(canonical)));
        }

        public static string GenerateNonce()
        {
            var bytes = new byte[12];
            using var rng = RandomNumberGenerator.Create();
            rng.GetBytes(bytes);
            return "n_" + ToHex(bytes);
        }

        private static string ToHex(byte[] bytes)
        {
            var sb = new StringBuilder(bytes.Length * 2);
            for (int i = 0; i < bytes.Length; i++)
                sb.Append(bytes[i].ToString("x2"));
            return sb.ToString();
        }
    }
}
