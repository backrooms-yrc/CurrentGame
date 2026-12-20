using System;

namespace CurrentGame.Sdk.Core
{
    public static class ErrorCodes
    {
        public const int Ok = 0;

        // Auth / HTTP codes
        public const int BadRequest = 1001;
        public const int Unauthorized = 1002;
        public const int Forbidden = 1003;
        public const int NotFound = 1004;
        public const int UserExists = 1005;
        public const int Banned = 1006;
        public const int NoEntitlement = 1007;
        public const int ReplayDetected = 1008;
        public const int InvalidHmac = 1009;
        public const int InvalidTimestamp = 1010;
        public const int InternalError = 1500;

        // Multiplayer codes
        public const int MpUnauthorized = 2001;
        public const int MpBadRequest = 2002;
        public const int MpRoomNotFound = 2003;
        public const int MpRoomFull = 2004;
        public const int MpWrongPassword = 2005;
        public const int MpNotHost = 2006;
        public const int MpAlreadyInRoom = 2007;
        public const int MpNotInRoom = 2008;
        public const int MpPayloadTooBig = 2009;
        public const int MpGameStarted = 2011;
        public const int MpDuplicateLogin = 2012;
        public const int MpBanned = 2013;
        public const int MpServerFull = 2014;
    }

    public static class OpCodes
    {
        public const int Auth = 1;
        public const int Ping = 2;
        public const int Pong = 3;
        public const int ForceKick = 4;

        public const int ListRooms = 10;
        public const int RoomList = 11;
        public const int CreateRoom = 12;
        public const int JoinRoom = 13;
        public const int LeaveRoom = 14;
        public const int SetReady = 15;
        public const int SetRoomProps = 16;
        public const int SetPlayerProps = 17;
        public const int StartGame = 18;
        public const int KickPlayer = 19;
        public const int TransferHost = 20;

        public const int MatchmakeJoin = 21;
        public const int MatchmakeCancel = 22;
        public const int MatchmakeFound = 23;
        public const int KcpTicket = 24;

        public const int RelayData = 30;
        public const int ServerRpc = 40;
        public const int ServerRpcResp = 41;

        public const int RoomSnapshot = 50;
        public const int PlayerJoined = 51;
        public const int PlayerLeft = 52;
        public const int PlayerReadyChanged = 53;
        public const int HostMigrated = 54;
        public const int RoomClosed = 55;
        public const int GameStarted = 56;
        public const int Error = 99;
    }

    public sealed class CurrentGameException : Exception
    {
        public int Code { get; }

        public CurrentGameException(int code, string message) : base(message)
        {
            Code = code;
        }
    }
}
