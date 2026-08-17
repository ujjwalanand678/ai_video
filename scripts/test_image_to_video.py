import requests
import json
import time
import os

API_BASE = "http://localhost:8081/api/v1"

def create_dummy_image():
    # JPEG magic numbers
    with open('dummy.jpg', 'wb') as f:
        f.write(b'\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00')
    return 'dummy.jpg'

def main():
    # 1. Register to get user and token
    print("Registering user...")
    uid = str(time.time())
    resp = requests.post(f"{API_BASE}/auth/register", json={
        "email": f"test_{uid}@example.com",
        "password": "password123",
        "full_name": "Test User"
    })
    
    if resp.status_code == 409:
        print("User already exists, let's login")
    
    resp = requests.post(f"{API_BASE}/auth/login", json={
        "email": f"test_{uid}@example.com",
        "password": "password123"
    })
    if resp.status_code != 200:
        print("Login failed:", resp.text)
        resp.raise_for_status()
    token = resp.json()["token"]
    headers = {"Authorization": f"Bearer {token}"}

    # 2. Upload an image
    print("Uploading image...")
    img_path = create_dummy_image()
    with open(img_path, 'rb') as f:
        img_data = f.read()

    # Upload using PUT to /uploads/test.jpg (since the endpoint allows any key)
    upload_url = f"http://localhost:8081/uploads/test_{uid}.jpg"
    put_resp = requests.put(upload_url, data=img_data, headers=headers)
    put_resp.raise_for_status()
    media_url = put_resp.json()["path"]
    print(f"Uploaded to {media_url}")

    # 3. Generate Video
    print("Submitting job...")
    job_req = {
        "prompt": "A beautiful sunset over the mountains",
        "type": "image_to_video",
        "media_url": media_url,
        "aspect_ratio": "16:9",
        "duration_sec": 5
    }
    gen_resp = requests.post(f"{API_BASE}/video/generate", json=job_req, headers=headers)
    if gen_resp.status_code != 202:
        print(f"Error submitting job: {gen_resp.text}")
        return
    
    job_id = gen_resp.json()["job_id"]
    print(f"Job ID: {job_id}")

    # 4. Poll job
    print("Polling job status...")
    while True:
        status_resp = requests.get(f"{API_BASE}/jobs/{job_id}", headers=headers)
        status_resp.raise_for_status()
        job_data = status_resp.json()
        status = job_data["status"]
        print(f"Status: {status}")
        if status in ["COMPLETED", "FAILED", "CANCELLED"]:
            print("Final data:", json.dumps(job_data, indent=2))
            break
        time.sleep(2)

if __name__ == "__main__":
    main()
