"""模拟数据发布（明确模拟，非真实工厂数据）：按 config/bindings.json 向 MQTT 发点位值。
用法: pip install paho-mqtt && python3 tools/sim-publish.py [broker_host] [port]
"""
import json,random,sys,time,pathlib
import paho.mqtt.client as mqtt
root=pathlib.Path(__file__).resolve().parent.parent
bindings=json.load(open(root/'config/bindings.json'))['bindings']
c=mqtt.Client(mqtt.CallbackAPIVersion.VERSION2,client_id='twin-sim')
c.connect(sys.argv[1] if len(sys.argv)>1 else '127.0.0.1', int(sys.argv[2]) if len(sys.argv)>2 else 1883)
c.loop_start(); print(f'模拟发布 {len(bindings)} 个点位，Ctrl-C 停')
try:
    while True:
        for b in bindings:
            lo=b['min'] if b['min'] is not None else 0; hi=b['max'] if b['max'] is not None else 100
            v=round(lo+(hi-lo)*(0.35+random.random()*0.3),2)
            c.publish(b['topic'],json.dumps({'value':v,'ts':int(time.time()*1000),'sim':True}))
        time.sleep(1)
except KeyboardInterrupt: pass
