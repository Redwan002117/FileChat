import { useState, useEffect } from 'react';
import { Command } from '@tauri-apps/plugin-shell';
import './App.css';

function App() {
  const [peerId, setPeerId] = useState<string>('Loading...');
  const [addrs, setAddrs] = useState<string[]>([]);
  const [targetAddr, setTargetAddr] = useState('');
  const [status, setStatus] = useState('');
  const [username, setUsername] = useState('');
  const [lookupName, setLookupName] = useState('');
  const [lookupResult, setLookupResult] = useState('');
  const [filePath, setFilePath] = useState(''); // For file transfer
  const [roomName, setRoomName] = useState('');
  const [chatMsg, setChatMsg] = useState('');
  const [messages, setMessages] = useState<{ sender_id: string, content: string, timestamp: string }[]>([]);
  const [contacts, setContacts] = useState<{ username: string, peer_id: string }[]>([]);

  // Fetch node info from Go backend
  useEffect(() => {
    // Spawn Sidecar
    const spawnBackend = async () => {
      try {
        const cmd = Command.sidecar('binaries/backend');
        const child = await cmd.spawn();
        console.log('Backend spawned with PID:', child.pid);
      } catch (err) {
        console.error('Failed to spawn backend:', err);
      }
    };
    spawnBackend();

    const fetchInfo = async () => {
      try {
        const res = await fetch('http://localhost:12345/info');
        const data = await res.json();
        setPeerId(data.peer_id);
        setAddrs(data.addrs || []);
      } catch (err) {
        console.error("Failed to fetch node info", err);
        setPeerId('Backend not running');
      }
    };

    const fetchContacts = async () => {
      try {
        const res = await fetch('http://localhost:12345/contacts');
        if (res.ok) {
          setContacts(await res.json());
        }
      } catch (e) { console.error("Failed to fetch contacts", e); }
    };

    const fetchMessages = async () => {
      try {
        const res = await fetch('http://localhost:12345/chat/messages');
        if (res.ok) {
          setMessages(await res.json());
        }
      } catch (e) { }
    }

    fetchInfo();
    fetchContacts();
    const interval = setInterval(() => { fetchInfo(); fetchContacts(); fetchMessages(); }, 5000);
    return () => clearInterval(interval);
  }, []);

  const handleConnect = async () => {
    setStatus('Connecting...');
    try {
      const res = await fetch('http://localhost:12345/connect', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ multiaddr: targetAddr }),
      });
      if (res.ok) {
        setStatus('Connection request sent!');
      } else {
        setStatus('Error connecting');
      }
    } catch (e) {
      setStatus('Failed to reach backend');
    }
  };

  return (
    <div className="container">
      <h1>FileChat P2P Node</h1>

      <div className="card">
        <h2>My Identity</h2>
        <p><strong>Peer ID:</strong> <code className="break-all">{peerId}</code></p>
        <h3>Listening Addresses:</h3>
        <ul>
          {addrs.map((addr) => (
            <li key={addr} className="break-all">{addr}</li>
          ))}
        </ul>
      </div>

      <div className="card">
        <h2>Discovery (Phonebook)</h2>

        <div style={{ marginBottom: '1rem' }}>
          <h3>Announce Identity</h3>
          <input
            type="text"
            placeholder="Username (e.g. alice)"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            className="input-field"
          />
          <button onClick={async () => {
            setStatus('Announcing...');
            try {
              const res = await fetch('http://localhost:12345/register', {
                method: 'POST',
                body: JSON.stringify({ username }),
              });
              const data = await res.json();
              setStatus(data.status || 'Announced');
            } catch (e) { setStatus('Error announcing'); }
          }}>Announce</button>
        </div>

        <div>
          <h3>Find User</h3>
          <input
            type="text"
            placeholder="Username to find"
            value={lookupName}
            onChange={(e) => setLookupName(e.target.value)}
            className="input-field"
          />
          <button onClick={async () => {
            setLookupResult('Searching DHT...');
            try {
              const res = await fetch(`http://localhost:12345/lookup?username=${lookupName}`);
              if (!res.ok) throw new Error('Not found');
              const data = await res.json();
              setLookupResult(`Found! ID: ${data.id} (Latency: ${data.latency_ms}ms)`);
              setTargetAddr(data.addrs && data.addrs[0] ? data.addrs[0] : '');
            } catch (e) { setLookupResult('User not found in DHT'); }
          }}>Search</button>

          <button style={{ marginLeft: '0.5rem', backgroundColor: '#e91e63' }} onClick={async () => {
            if (!lookupResult.includes("Found! ID:")) return;
            const id = lookupResult.split("ID: ")[1];
            setStatus('Calling ' + id + '...');
            try {
              await fetch('http://localhost:12345/call', {
                method: 'POST',
                body: JSON.stringify({ peer_id: id }),
              });
            } catch (e) { setStatus('Call failed'); }
          }}>Call</button>

          <button style={{ marginLeft: '0.5rem', backgroundColor: '#4caf50' }} onClick={async () => {
            if (!lookupResult.includes("Found! ID:")) return;
            const id = lookupResult.split("ID: ")[1];
            try {
              await fetch('http://localhost:12345/contacts', {
                method: 'POST',
                body: JSON.stringify({ username: lookupName, peer_id: id }),
              });
              setStatus('Contact saved!');
            } catch (e) { setStatus('Save failed'); }
          }}>Save</button>

          <p>{lookupResult}</p>
        </div>
      </div>

      <div className="card">
        <h2>Contacts</h2>
        {contacts.length === 0 ? <p>No contacts saved.</p> : (
          <ul>
            {contacts.map(c => (
              <li key={c.username}>
                <strong>{c.username}</strong>: <code className="break-all">{c.peer_id}</code>
                <button style={{ marginLeft: '0.5rem', padding: '0.2rem 0.5rem', fontSize: '0.8em' }} onClick={() => {
                  setLookupResult(`Found! ID: ${c.peer_id}`);
                  setTargetAddr(''); // We assume DHT handles IP finding or connection reuse
                }}>Select</button>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="card">
        <h2>File Transfer (God Mode)</h2>
        <input
          type="text"
          placeholder="Absolute Path to File (e.g. C:\Users\Alice\video.mp4)"
          value={filePath}
          onChange={(e) => setFilePath(e.target.value)}
          className="input-field"
        />
        <button style={{ backgroundColor: '#00bcd4' }} onClick={async () => {
          // We need a peer ID to send to. For MVP, using Connected Peer or Lookup Result
          let targetId = "";
          if (lookupResult.includes("Found! ID:")) {
            targetId = lookupResult.split("ID: ")[1];
            // Clean up ID from latency info
            targetId = targetId.split(" ")[0];
          } else if (status.includes("Calling ")) {
            targetId = status.split("Calling ")[1].replace("...", "");
          } else {
            setStatus("Find or Call a user first to define target");
            return;
          }

          setStatus('Sending file to ' + targetId + '...');
          try {
            await fetch('http://localhost:12345/transfer', {
              method: 'POST',
              body: JSON.stringify({ peer_id: targetId, file_path: filePath }),
            });
            setTimeout(() => setStatus('File sent!'), 2000);
          } catch (e) { setStatus('Transfer trigger failed'); }
        }}>Send File</button>
      </div>

      <div className="card">
        <h2>Active Call</h2>
        <div style={{ display: 'flex', gap: '1rem', justifyContent: 'center' }}>
          <div style={{ width: '320px', height: '240px', background: '#000', borderRadius: '8px', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <span style={{ color: '#666' }}>Remote Video</span>
          </div>
          <div style={{ width: '160px', height: '120px', background: '#333', borderRadius: '8px', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <span style={{ color: '#888' }}>Local</span>
          </div>
        </div>
        <div style={{ marginTop: '1rem', display: 'flex', gap: '1rem', justifyContent: 'center' }}>
          <button style={{ background: '#f44336' }}>End Call</button>
          <button>Mute Mic</button>
          <button>Stop Camera</button>
        </div>
      </div>

      <div className="card">
        <h2>Multi-Party Mesh</h2>
        <input
          type="text"
          placeholder="Room Name (e.g. Lobby)"
          value={roomName}
          onChange={(e) => setRoomName(e.target.value)}
          className="input-field"
        />
        <button style={{ backgroundColor: '#9c27b0' }} onClick={async () => {
          setStatus('Joining room ' + roomName + '...');
          try {
            await fetch('http://localhost:12345/rooms/join', {
              method: 'POST',
              body: JSON.stringify({ room_name: roomName }),
            });
            setStatus('Joined ' + roomName + '! Searching for peers...');
          } catch (e) { setStatus('Join failed'); }
        }}>Join Room</button>

        <div style={{ marginTop: '1rem', border: '1px solid #333', padding: '0.5rem', height: '150px', overflowY: 'auto', background: '#1e1e1e' }}>
          {messages.map((m, i) => (
            <div key={i} style={{ fontSize: '0.9em', marginBottom: '4px' }}>
              <span style={{ color: '#03a9f4', fontWeight: 'bold' }}>{m.sender_id.substring(0, 8)}</span>: {m.content}
            </div>
          ))}
        </div>
        <div style={{ marginTop: '0.5rem', display: 'flex' }}>
          <input type="text" className="input-field" placeholder="Chat..." value={chatMsg} onChange={e => setChatMsg(e.target.value)} />
          <button onClick={async () => {
            if (!roomName) return alert("Join a room first");
            await fetch('http://localhost:12345/chat/send', {
              method: 'POST', body: JSON.stringify({ room_name: roomName, content: chatMsg })
            });
            setChatMsg('');
          }}>Send</button>
        </div>
      </div>

      <div className="card">
        <h2>Connect to Peer</h2>
        <input
          type="text"
          placeholder="/ip4/..."
          value={targetAddr}
          onChange={(e) => setTargetAddr(e.target.value)}
          className="input-field"
        />
        <button onClick={handleConnect}>Connect</button>
        <button style={{ marginLeft: '0.5rem', backgroundColor: '#e91e63' }} onClick={async () => {
          // Extract Peer ID from multiaddr (typically ends with /p2p/Qm...)
          // This is a naive parse for demo purposes
          if (!targetAddr.includes("/p2p/")) {
            setStatus("Add a full multiaddr to call");
            return;
          }
          const parts = targetAddr.split("/p2p/");
          const id = parts[parts.length - 1];

          setStatus('Calling ' + id + '...');
          try {
            await fetch('http://localhost:12345/call', {
              method: 'POST',
              body: JSON.stringify({ peer_id: id }),
            });
          } catch (e) { setStatus('Call failed'); }
        }}>Call</button>
        <p>{status}</p>
      </div>
    </div>
  );
}

export default App;
